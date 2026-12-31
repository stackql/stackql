package policy_test

import (
	"testing"

	"github.com/stackql/stackql/pkg/mcp_server/policy"
)

func TestClassifyQuery(t *testing.T) {
	cases := []struct {
		sql  string
		want policy.QueryClass
	}{
		{"", policy.QueryClassUnknown},
		{"   ", policy.QueryClassUnknown},
		{"select * from google.storage.buckets", policy.QueryClassSelect},
		{"select * from t", policy.QueryClassUnknown},
		{"  SELECT 1", policy.QueryClassSelect},
		{"Show methods in x.y.z;", policy.QueryClassSelect},
		{"describe x.y", policy.QueryClassSelect},
		{"describe stackql_preview.iac.run", policy.QueryClassSelect},
		{"desc x.y", policy.QueryClassSelect}, // issue #773: DESC aliases DESCRIBE
		{"DESC EXTENDED x.y.z", policy.QueryClassSelect},
		{"EXPLAIN select 1", policy.QueryClassSelect},
		{"insert into t values (1)", policy.QueryClassMutationCreate},
		{"UPDATE t SET a=1", policy.QueryClassMutationCreate},
		{"replace into t (a) values (1)", policy.QueryClassMutationCreate},
		{"merge into t using s on (...) when matched ...", policy.QueryClassMutationCreate},
		{"UPSERT into t ...", policy.QueryClassMutationCreate},
		{"delete from t", policy.QueryClassMutationDelete},
		{"EXEC google.compute.instances.start @project='x'", policy.QueryClassLifecycle},
		{"   exec aws.foo.bar @a='1'", policy.QueryClassLifecycle},
		{"select status from (exec stackql_native_test.casing.activate.activate @id = 'x')", policy.QueryClassLifecycle},
		{"insert into stackql_preview.iac.run (collection, resources) values ('test', '[]') returning *", policy.QueryClassMutationCreate},
		{"-- destroy collection\nDELETE FROM iac.run WHERE collection = 'test' RETURNING *", policy.QueryClassMutationDelete},
		{"UPDATE stackql_preview.iac.recover SET outcome = 'absent' WHERE collection = 'test' RETURNING *", policy.QueryClassMutationCreate},
		{"select * from stackql_preview.iac.run", policy.QueryClassSelect},
		{"select * from iac.run", policy.QueryClassUnknown},
		{"describe stackql_preview.iac.recover", policy.QueryClassSelect},
		{"select 'stackql_preview.iac.recover' as description", policy.QueryClassSelect},
		{"select * from stackql_preview.iac.ledger", policy.QueryClassSelect},
		{"select * from \"stackql_preview.iac.run\"", policy.QueryClassUnknown},
		{"select * from `stackql_preview`.`iac`.`destroy`", policy.QueryClassUnknown},
		{"select * from hidden_view", policy.QueryClassUnknown},
		{"select * from storage.buckets", policy.QueryClassUnknown},
		{"select * from (select status from (exec x.y.z)) q", policy.QueryClassLifecycle},
		{"WITH q AS (select status from (exec x.y.z)) select * from q", policy.QueryClassLifecycle},
		{"vacuum foo", policy.QueryClassUnknown},
		{"-- comment then select", policy.QueryClassUnknown}, // first token is the comment marker
		// Effect-looking text in strings, identifiers and comments is not SQL effect syntax.
		{"select 'EXEC x.y.z' as description", policy.QueryClassSelect},
		{"select \"EXEC\" from google.storage.buckets", policy.QueryClassSelect},
		{"select 1 /* EXEC x.y.z */", policy.QueryClassSelect},
		{"select 1 -- EXEC x.y.z\n", policy.QueryClassSelect},
		{"select 'stackql_preview.iac.run' as relation_name", policy.QueryClassSelect},
		{"select * from stackql_preview.iac.runtime", policy.QueryClassSelect},
		// A common table expression heading a query body is read-only.
		{"WITH t AS (SELECT 1) SELECT * FROM t", policy.QueryClassSelect},
		{"  with weekly as (select week from google.storage.buckets) select * from weekly", policy.QueryClassSelect},
		{"WITH a AS (SELECT 1), b AS (SELECT 2) SELECT * FROM a JOIN b ON 1=1", policy.QueryClassSelect},
		{"WITH a AS (SELECT * FROM hidden_view) SELECT * FROM a", policy.QueryClassUnknown},
		{"SELECT * FROM (WITH hidden_view AS (SELECT 1) SELECT * FROM hidden_view) q JOIN hidden_view ON 1=1", policy.QueryClassUnknown},
		{"WITH t AS (SELECT 'UPDATE') SELECT * FROM t", policy.QueryClassSelect},
		{"WITH t AS (SELECT 1 /* EXEC x.y.z */) SELECT * FROM t", policy.QueryClassSelect},
		// A recursive CTE is classified from its anchor and recursive terms.
		{"WITH RECURSIVE nums(n) AS (SELECT 1 AS n UNION ALL SELECT n + 1 AS n FROM nums WHERE n < 4) SELECT n FROM nums", policy.QueryClassSelect},
		{"WITH RECURSIVE walk(id) AS (SELECT f.id FROM google.cloudresourcemanager.folders f WHERE f.parent = 'x' UNION ALL SELECT f.id FROM walk w JOIN google.cloudresourcemanager.folders f ON f.parent = w.id) SELECT id FROM walk", policy.QueryClassSelect},
		{"WITH RECURSIVE walk(id) AS (SELECT id FROM hidden_view UNION ALL SELECT id FROM walk) SELECT id FROM walk", policy.QueryClassUnknown},
		{"WITH RECURSIVE walk(id) AS (SELECT 1 AS id UNION ALL SELECT w.id FROM walk w JOIN hidden_view h ON h.id = w.id) SELECT id FROM walk", policy.QueryClassUnknown},
		{"WITH RECURSIVE nums(n) AS (SELECT 1 AS n UNION ALL SELECT n + 1 AS n FROM nums WHERE n < 4) SELECT n FROM nums; delete from t", policy.QueryClassMutationDelete},
		// A CTE may also head a mutation; those must not be classed read-only.
		{"WITH t AS (SELECT 1) DELETE FROM x WHERE id IN (SELECT * FROM t)", policy.QueryClassUnknown},
		{"WITH t AS (SELECT 1) INSERT INTO x SELECT * FROM t", policy.QueryClassUnknown},
		{"with t as (select 1) update x set a = 1", policy.QueryClassUnknown},
		{"WITH", policy.QueryClassUnknown},
		{"SELECT", policy.QueryClassUnknown},
		// Every statement is classified; the most privileged one decides.
		{"SELECT 1; delete from t", policy.QueryClassMutationDelete},
		{"SELECT 1;\nEXEC a.b.c", policy.QueryClassLifecycle},
		{"select 1; insert into t values (1)", policy.QueryClassMutationCreate},
		{"insert into t values (1); select 1", policy.QueryClassMutationCreate},
		{"SELECT 1; create table t (x int)", policy.QueryClassUnknown},
		{"SELECT;DELETE FROM t", policy.QueryClassUnknown},
		{"select 1; select 2;", policy.QueryClassSelect},
		{"select ';' as semi", policy.QueryClassSelect}, // quoted separator does not split
		{";", policy.QueryClassUnknown},
	}
	for _, c := range cases {
		t.Run(c.sql, func(t *testing.T) {
			got := policy.ClassifyQuery(c.sql)
			if got != c.want {
				t.Errorf("ClassifyQuery(%q) = %v, want %v", c.sql, got, c.want)
			}
		})
	}
}

func TestGateDecision_FullAccessAllowsEverything(t *testing.T) {
	for _, cls := range []policy.QueryClass{
		policy.QueryClassSelect, policy.QueryClassMutationCreate,
		policy.QueryClassMutationDelete, policy.QueryClassLifecycle,
	} {
		d, _ := policy.GateDecision(policy.ModeFullAccess, cls)
		if d != policy.DecisionAllow {
			t.Errorf("full_access should allow %v, got %v", cls, d)
		}
	}
}

func TestGateDecision_ReadOnlyRefusesMutations(t *testing.T) {
	d, _ := policy.GateDecision(policy.ModeReadOnly, policy.QueryClassSelect)
	if d != policy.DecisionAllow {
		t.Errorf("read_only should allow select, got %v", d)
	}
	for _, cls := range []policy.QueryClass{
		policy.QueryClassMutationCreate, policy.QueryClassMutationDelete, policy.QueryClassLifecycle,
	} {
		d, reason := policy.GateDecision(policy.ModeReadOnly, cls)
		if d != policy.DecisionRefuseImmediate {
			t.Errorf("read_only should refuse %v, got %v", cls, d)
		}
		if reason == "" || !contains(reason, "read_only") {
			t.Errorf("reason should mention read_only, got %q", reason)
		}
	}
}

func TestGateDecision_DeleteSafeAllowsCreateRefusesDeleteAndLifecycle(t *testing.T) {
	for _, cls := range []policy.QueryClass{policy.QueryClassSelect, policy.QueryClassMutationCreate} {
		d, _ := policy.GateDecision(policy.ModeDeleteSafe, cls)
		if d != policy.DecisionAllow {
			t.Errorf("delete_safe should allow %v, got %v", cls, d)
		}
	}
	for _, cls := range []policy.QueryClass{policy.QueryClassMutationDelete, policy.QueryClassLifecycle} {
		d, reason := policy.GateDecision(policy.ModeDeleteSafe, cls)
		if d != policy.DecisionNeedsApproval {
			t.Errorf("delete_safe should need approval for %v, got %v", cls, d)
		}
		if !contains(reason, "delete_safe") {
			t.Errorf("reason should mention delete_safe, got %q", reason)
		}
	}
}

func TestGateDecision_SafeNeedsApprovalForAllMutations(t *testing.T) {
	d, _ := policy.GateDecision(policy.ModeSafe, policy.QueryClassSelect)
	if d != policy.DecisionAllow {
		t.Errorf("safe should allow select")
	}
	for _, cls := range []policy.QueryClass{
		policy.QueryClassMutationCreate, policy.QueryClassMutationDelete, policy.QueryClassLifecycle,
	} {
		d, reason := policy.GateDecision(policy.ModeSafe, cls)
		if d != policy.DecisionNeedsApproval {
			t.Errorf("safe should need approval for %v, got %v", cls, d)
		}
		if !contains(reason, "safe") {
			t.Errorf("reason should mention safe, got %q", reason)
		}
	}
}

func TestGateDecision_EmptyAndUnknownDefaultToSafe(t *testing.T) {
	for _, mode := range []string{"", "bogus"} {
		d, _ := policy.GateDecision(mode, policy.QueryClassSelect)
		if d != policy.DecisionAllow {
			t.Errorf("mode %q + select should allow, got %v", mode, d)
		}
		d, reason := policy.GateDecision(mode, policy.QueryClassMutationCreate)
		if d != policy.DecisionNeedsApproval {
			t.Errorf("mode %q + create should need approval, got %v", mode, d)
		}
		if !contains(reason, "safe") {
			t.Errorf("reason should fall back to safe, got %q", reason)
		}
	}
}

func TestIsLegalMode(t *testing.T) {
	for _, m := range []string{"", "read_only", "safe", "delete_safe", "full_access"} {
		if !policy.IsLegalMode(m) {
			t.Errorf("%q should be legal", m)
		}
	}
	for _, m := range []string{"readonly", "Safe", "FULL_ACCESS", "bogus"} {
		if policy.IsLegalMode(m) {
			t.Errorf("%q should not be legal", m)
		}
	}
}

func TestNewPolicy_UsesDefaultClassWhenSQLEmpty(t *testing.T) {
	p := policy.NewPolicy(policy.ModeSafe, "", policy.QueryClassSelect)
	if p.Class() != policy.QueryClassSelect {
		t.Errorf("class = %v, want select", p.Class())
	}
	if p.Decision() != policy.DecisionAllow {
		t.Errorf("decision = %v, want allow", p.Decision())
	}
	if p.Reason() != "" {
		t.Errorf("reason = %q, want empty", p.Reason())
	}
}

func TestNewPolicy_ClassifiesSQLWhenPresent(t *testing.T) {
	p := policy.NewPolicy(policy.ModeReadOnly, "delete from t", policy.QueryClassUnknown)
	if p.Class() != policy.QueryClassMutationDelete {
		t.Errorf("class = %v, want mutation_delete", p.Class())
	}
	if p.Decision() != policy.DecisionRefuseImmediate {
		t.Errorf("decision = %v, want refuse_immediate", p.Decision())
	}
	if !contains(p.Reason(), "read_only") {
		t.Errorf("reason should mention read_only, got %q", p.Reason())
	}
}

func TestNewPolicy_DeleteSafeFlowsThrough(t *testing.T) {
	pCreate := policy.NewPolicy(policy.ModeDeleteSafe, "insert into t values (1)", policy.QueryClassUnknown)
	if pCreate.Decision() != policy.DecisionAllow {
		t.Errorf("insert under delete_safe should allow, got %v", pCreate.Decision())
	}
	pDelete := policy.NewPolicy(policy.ModeDeleteSafe, "delete from t", policy.QueryClassUnknown)
	if pDelete.Decision() != policy.DecisionNeedsApproval {
		t.Errorf("delete under delete_safe should need approval, got %v", pDelete.Decision())
	}
	if !contains(pDelete.Reason(), "delete_safe") {
		t.Errorf("reason should mention delete_safe, got %q", pDelete.Reason())
	}
}

func TestNewPolicy_SQLOverridesDefaultClass(t *testing.T) {
	// defaultClass=Select but SQL says EXEC -> Lifecycle wins.
	p := policy.NewPolicy(policy.ModeReadOnly, "EXEC a.b.c", policy.QueryClassSelect)
	if p.Class() != policy.QueryClassLifecycle {
		t.Errorf("class = %v, want lifecycle (SQL should override default)", p.Class())
	}
	if p.Decision() != policy.DecisionRefuseImmediate {
		t.Errorf("decision = %v, want refuse_immediate", p.Decision())
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || indexOf(s, substr) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestIsLongRunningIaC(t *testing.T) {
	cases := []struct {
		sql  string
		want bool
	}{
		{"INSERT INTO stackql_preview.iac.run (collection, resources) VALUES ('c', '[]') RETURNING *", true},
		{"insert into stackql_preview.iac.run (collection, resources_file) values ('c', 'r.json')", true},
		{"DELETE FROM stackql_preview.iac.run WHERE collection = 'c' AND state = 'demo' RETURNING *", true},
		{"INSERT INTO stackql_preview.iac.plan (collection, change_set) VALUES ('c', '{}') RETURNING status", true},
		{"INSERT INTO stackql_preview.iac.run (collection, resources) VALUES ('c', '[]');", true},
		{"SELECT resource_key FROM stackql_preview.iac.plan WHERE collection = 'c' AND resources = '[]'", false},
		{"DELETE FROM stackql_preview.iac.plan WHERE collection = 'c'", false},
		{"UPDATE stackql_preview.iac.recover SET outcome = 'absent' WHERE collection = 'c'", false},
		{"SELECT * FROM stackql_preview.iac.ledger WHERE collection = 'c'", false},
		{"INSERT INTO iac.run (collection, resources) VALUES ('c', '[]')", false},
		{"INSERT INTO run (collection, resources) VALUES ('c', '[]')", false},
		{"INSERT INTO google.compute.instances (project, zone, name) VALUES ('p', 'z', 'n')", false},
		{"DELETE FROM google.compute.instances WHERE project = 'p'", false},
		{"INSERT INTO stackql_preview.iac.run (collection, resources) VALUES ('c', '[]'); " +
			"DELETE FROM stackql_preview.iac.run WHERE collection = 'c'", false},
		{"", false},
		{"not sql at all", false},
	}
	for _, tc := range cases {
		if got := policy.IsLongRunningIaC(tc.sql); got != tc.want {
			t.Errorf("IsLongRunningIaC(%q) = %v, want %v", tc.sql, got, tc.want)
		}
	}
}

func TestPruningApplyRequiresDeleteApproval(t *testing.T) {
	query := "INSERT INTO stackql_preview.iac.run (collection, resources, prune) VALUES ('cohort', '[]', 1)"
	if got := policy.ClassifyQuery(query); got != policy.QueryClassMutationDelete {
		t.Fatalf("pruning apply class = %v, want delete", got)
	}
}
