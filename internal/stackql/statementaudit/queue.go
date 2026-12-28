package statementaudit

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib" // Register the SQLite driver for the private outbox.
)

const (
	maxPending = 10000
	maxRetry   = 30 * time.Second
)

type outbox struct {
	db     *sql.DB
	base   string
	wake   chan struct{}
	stop   context.CancelFunc
	done   chan struct{}
	broken atomic.Bool
}

func install(d *destination) {
	old := endpoint.Swap(d)
	if old != nil && old.queue != nil {
		old.queue.stop()
		<-old.queue.done
		_ = old.queue.db.Close()
	}
}

// Only the process holding the exclusive SQLite lock may start listeners.
// Wait on contention alone. Corrupt storage and configuration errors are fatal.
func ownOutbox(path, base string, standby bool) (*outbox, error) {
	if !standby {
		return openOutbox(path, base)
	}
	const marker = "/tmp/stackql-standby"
	if err := os.Mkdir(marker, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	defer os.Remove(marker)
	for {
		q, err := openOutbox(path, base)
		var dbErr *sqlite.Error
		if !errors.As(err, &dbErr) || dbErr.Code() != sqlite3.SQLITE_BUSY {
			return q, err
		}
		time.Sleep(time.Second)
	}
}

// SQLite expects the drive letter in the path of file:///C:/..., never in the authority.
func queueURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path}
	return u.String()
}

func openOutbox(path, base string) (*outbox, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("audit queue requires an absolute path")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite",
		queueURI(path)+"?_pragma=locking_mode(exclusive)&_pragma=synchronous(FULL)&_pragma=journal_mode(DELETE)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = initialize(db, base); err != nil {
		_ = db.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	q := &outbox{db: db, base: base, wake: make(chan struct{}, 1), stop: cancel, done: make(chan struct{})}
	go q.run(ctx)
	return q, nil
}

func initialize(db *sql.DB, base string) error {
	_, err := db.Exec(`BEGIN EXCLUSIVE; CREATE TABLE IF NOT EXISTS pending (
 id TEXT PRIMARY KEY, target TEXT NOT NULL, actor TEXT NOT NULL, resource TEXT NOT NULL,
 start INTEGER NOT NULL, finish INTEGER, outcome TEXT);
 CREATE INDEX IF NOT EXISTS ready ON pending(finish); COMMIT`)
	if err != nil {
		return err
	}
	var mismatch bool
	if err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM pending WHERE target<>?)", base).Scan(&mismatch); err != nil {
		return err
	}
	if mismatch {
		return errors.New("pending audit records belong to a different collector")
	}
	// Exclusive ownership means all unfinished statements belong to a prior process.
	_, err = db.Exec("UPDATE pending SET outcome='unknown', finish=? WHERE finish IS NULL", time.Now().UnixNano())
	return err
}

// Reserve commits the intent before planning or performing provider work.
func (e *event) Reserve() error {
	if e.queue == nil || e.reserved {
		return nil
	}
	if e.queue.broken.Load() {
		return errors.New("audit queue unavailable")
	}
	e.id = newID()
	result, err := e.queue.db.Exec(`INSERT INTO pending(id,target,actor,resource,start)
 SELECT ?,?,?,?,? WHERE (SELECT count(*) FROM pending) < ?`,
		e.id, e.base, e.actor, e.resource, e.start.UnixNano(), maxPending)
	if err != nil {
		return errors.New("cannot persist audit intent")
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return errors.New("audit queue full")
	}
	e.reserved = true
	return nil
}

func (q *outbox) complete(e *event, outcome string) error {
	res, err := q.db.Exec("UPDATE pending SET actor=?,resource=?,outcome=?,finish=? WHERE id=? AND finish IS NULL",
		e.actor, e.resource, outcome, time.Now().UnixNano(), e.id)
	if err == nil {
		var n int64
		n, err = res.RowsAffected()
		if err == nil && n == 1 {
			select {
			case q.wake <- struct{}{}:
			default:
			}
			return nil
		}
	}
	q.broken.Store(true)
	return errors.New("cannot persist audit outcome")
}

func (q *outbox) deliver() error {
	e := event{destination: destination{base: q.base, queue: q}}
	var start, finish int64
	var outcome string
	err := q.db.QueryRow(`SELECT id,actor,resource,start,finish,outcome FROM pending
 WHERE finish IS NOT NULL ORDER BY finish,rowid LIMIT 1`).Scan(&e.id, &e.actor, &e.resource, &start, &finish, &outcome)
	if err != nil {
		return err
	}
	e.start = time.Unix(0, start)
	if !e.publish(outcome, time.Unix(0, finish)) {
		return errors.New("audit export unacknowledged")
	}
	_, err = q.db.Exec("DELETE FROM pending WHERE id=?", e.id)
	return err
}

func (q *outbox) run(ctx context.Context) {
	defer close(q.done)
	delay := time.Second
	for ctx.Err() == nil {
		err := q.deliver()
		switch {
		case err == nil:
			delay = time.Second
		case errors.Is(err, sql.ErrNoRows):
			select {
			case <-q.wake:
			case <-ctx.Done():
				return
			}
		default:
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return
			}
			delay = min(maxRetry, delay+delay)
		}
	}
}
