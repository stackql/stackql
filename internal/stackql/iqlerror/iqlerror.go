package iqlerror

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/stackql/stackql/internal/stackql/logging"
)

func GetStatementNotSupportedError(stmtName string) error {
	return fmt.Errorf("statement type = '%s' not yet supported", stmtName)
}

func PrintErrorAndExitOneIfNil(subject interface{}, msg string) {
	if subject == nil {
		fmt.Fprintln(os.Stderr, fmt.Sprintln(msg))
		os.Exit(1)
	}
}

func PrintErrorAndExitOneWithMessage(msg string) {
	fmt.Fprintln(os.Stderr, fmt.Sprintln(msg))
	os.Exit(1)
}

func PrintErrorAndExitOneIfError(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, fmt.Sprintln(err.Error()))
		os.Exit(1)
	}
}

// ErrInternal is the client-facing error for a recovered panic; the panic
// value and stack stay in the server log.
var ErrInternal = errors.New("internal error while executing the request")

// RecoverAsError must be deferred directly. It turns a panic in the calling
// goroutine into ErrInternal stored in target and logs the detail server side.
func RecoverAsError(target *error, boundary string) {
	if r := recover(); r != nil {
		logging.GetLogger().Errorf("recovered panic in %s: %v\n%s", boundary, r, debug.Stack())
		*target = ErrInternal
	}
}

//nolint:errcheck,forbidigo // This is a panic handler, so we don't want to return an error
func HandlePanic(outFile io.Writer) {
	if r := recover(); r != nil {
		msg := fmt.Sprintln("Error: Recovered in HandlePanic():", r)
		if outFile != nil {
			outFile.Write([]byte(msg))
		} else {
			fmt.Print(msg)
		}
	}
}
