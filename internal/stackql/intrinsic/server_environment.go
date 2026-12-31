package intrinsic

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/pkg/query"

	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

func bindServerEnvironment(q query.Unresolved, tables map[string]omnisdk.Table) (query.Unresolved, error) {
	return omnisdk.BindServerInputs(q, tables, os.LookupEnv)
}

func unresolvedServerParams(method omnisdk.DocMethod, defaults map[string]string) ([]string, error) {
	return omnisdk.NewDocMethodInputResolver(method, defaults, os.LookupEnv).Required(method.RequiredParams, nil)
}

func sessionParameterDefaults(ctx queryContext, address string) map[string]string {
	if host, ok := ctx.(interface {
		ProviderBindingParams(string) map[string]string
	}); ok {
		return host.ProviderBindingParams(address)
	}
	return nil
}

func bindExecServerInputs(
	ctx queryContext, address string, signature omnisdk.MethodSignature, params map[string]string,
) error {
	resolver := omnisdk.NewMethodInputResolver(
		[]omnisdk.MethodSignature{signature}, sessionParameterDefaults(ctx, address), os.LookupEnv,
	)
	bindings, err := resolver.Resolve(func(name string) bool {
		_, exists := params[name]
		return exists
	})
	if err != nil {
		return err
	}
	maps.Copy(params, bindings)
	return nil
}

func explicitServerBinding(q query.Unresolved, alias, name string) bool {
	matches := func(e query.Expr) bool {
		col, ok := e.(query.Column)
		return ok && col.Name() == name && (col.Qualifier() == "" || col.Qualifier() == alias)
	}
	predicates := slices.Clone(q.Where())
	for _, join := range q.From() {
		predicates = append(predicates, join.On()...)
	}
	for _, predicate := range predicates {
		switch p := predicate.(type) {
		case query.Compare:
			if p.Op() == query.Eq && (matches(p.Left()) || matches(p.Right())) {
				return true
			}
		case query.In:
			if matches(p.Expr()) {
				return true
			}
		}
	}
	target := q.Target()
	if target == nil || target.Resource().Alias() != alias {
		return false
	}
	return slices.ContainsFunc(target.Set(), func(assignment query.Assignment) bool { return assignment.Column() == name })
}

// bindReadPageSize retains the CLI's request size independently of a SQL LIMIT.
// Only declared query parameters are supplied, and explicit SQL bindings win.
func bindReadPageSize(q query.Unresolved, tables map[string]omnisdk.Table, size int) (query.Unresolved, error) {
	if size <= 0 {
		return q, nil
	}
	where := slices.Clone(q.Where())
	for _, alias := range slices.Sorted(maps.Keys(tables)) {
		if q.Target() != nil && q.Target().Resource().Alias() == alias {
			continue
		}
		for _, method := range tables[alias].Methods() {
			for _, parameter := range method.Params() {
				if parameter.In() == "query" && parameter.Name() == "maxResults" && !explicitServerBinding(q, alias, "maxResults") {
					where = append(where, query.NewEq(query.NewColumn(alias, "maxResults"), query.NewLiteral(size)))
					break
				}
			}
			break
		}
	}
	return queryWithWhere(q, where)
}

func queryWithWhere(q query.Unresolved, where []query.Predicate) (query.Unresolved, error) {
	if target := q.Target(); target != nil {
		return query.NewMutation(target, q.From(), where, q.Select())
	}
	return query.New(q.From(), where, q.Select())
}

const (
	serverVariablePolicyOpen   = "open"
	serverVariablePolicyStrict = "strict"
)

// strictServerVariables reports whether the operator selected the strict server-variable policy.
func strictServerVariables(ctx queryContext) (bool, error) {
	switch policy := ctx.GetRuntimeContext().HTTPServerVariablePolicy; policy {
	case "", serverVariablePolicyOpen:
		return false, nil
	case serverVariablePolicyStrict:
		return true, nil
	default:
		return false, fmt.Errorf("invalid %s %q; use %q or %q",
			dto.HTTPServerVariablePolicyKey, policy, serverVariablePolicyOpen, serverVariablePolicyStrict)
	}
}

// checkServerVariablePolicy refuses query-supplied server variables that the strict policy forbids,
// before any endpoint is resolved or request sent.
func checkServerVariablePolicy(ctx queryContext, q query.Unresolved, tables map[string]omnisdk.Table) error {
	strict, err := strictServerVariables(ctx)
	if err != nil || !strict {
		return err
	}
	return checkServerVariableOverrides(q, tables)
}

func checkServerVariableOverrides(q query.Unresolved, tables map[string]omnisdk.Table) error {
	for _, alias := range slices.Sorted(maps.Keys(tables)) {
		specs := serverVariableSpecs(tables[alias].Methods())
		for _, name := range slices.Sorted(maps.Keys(specs)) {
			values, literal, supplied := queryServerVariableValues(q, alias, name)
			if !supplied {
				continue
			}
			if err := checkServerVariable(name, specs[name], values, literal); err != nil {
				return fmt.Errorf("%s: %w", alias, err)
			}
		}
	}
	return nil
}

// checkExecServerVariablePolicy applies the strict policy to EXEC inputs and session parameter defaults.
func checkExecServerVariablePolicy(
	ctx queryContext, address string, signature omnisdk.MethodSignature, params map[string]string,
) error {
	strict, err := strictServerVariables(ctx)
	if err != nil || !strict {
		return err
	}
	defaults := sessionParameterDefaults(ctx, address)
	specs := serverVariableSpecs([]omnisdk.MethodSignature{signature})
	for _, name := range slices.Sorted(maps.Keys(specs)) {
		value, supplied := params[name]
		if !supplied {
			value, supplied = defaults[name]
		}
		if !supplied {
			continue
		}
		if err = checkServerVariable(name, specs[name], []string{value}, true); err != nil {
			return err
		}
	}
	return nil
}

func serverVariableSpecs(methods []omnisdk.MethodSignature) map[string][]omnisdk.ServerVariableSpec {
	specs := map[string][]omnisdk.ServerVariableSpec{}
	for _, method := range methods {
		declared, ok := method.(omnisdk.ServerVariableSpecs)
		if !ok {
			continue
		}
		for name, spec := range declared.ServerVariableSpecs() {
			specs[name] = append(specs[name], spec)
		}
	}
	return specs
}

func checkServerVariable(name string, specs []omnisdk.ServerVariableSpec, values []string, literal bool) error {
	for _, spec := range specs {
		resolver := omnisdk.NewServerVariableResolver(spec)
		if resolver.Declared() {
			if _, pinned, err := resolver.Resolve(name, os.LookupEnv); err == nil && pinned {
				return fmt.Errorf("server variable %q is pinned by the operator's environment and cannot be overridden", name)
			}
		}
		if len(spec.Enum) == 0 {
			continue
		}
		if !literal {
			return fmt.Errorf("server variable %q must be a literal value from its declared enum", name)
		}
		for _, value := range values {
			if !spec.Permits(value) {
				return fmt.Errorf("server variable %q value %q is not in its declared enum %v", name, value, spec.Enum)
			}
		}
	}
	return nil
}

// queryServerVariableValues returns the values a query binds to alias.name, whether every binding
// is a literal, and whether the query binds it at all.
//
//nolint:gocognit // One pass over the predicate and assignment forms a binding can take.
func queryServerVariableValues(q query.Unresolved, alias, name string) ([]string, bool, bool) {
	matches := func(e query.Expr) bool {
		col, ok := e.(query.Column)
		return ok && col.Name() == name && (col.Qualifier() == "" || col.Qualifier() == alias)
	}
	var values []string
	literal, supplied := true, false
	add := func(e query.Expr) {
		supplied = true
		if value, ok := e.(query.Literal); ok {
			values = append(values, fmt.Sprint(value.Value()))
			return
		}
		literal = false
	}
	predicates := slices.Clone(q.Where())
	for _, join := range q.From() {
		predicates = append(predicates, join.On()...)
	}
	for _, predicate := range predicates {
		switch p := predicate.(type) {
		case query.Compare:
			if p.Op() != query.Eq {
				continue
			}
			if matches(p.Left()) {
				add(p.Right())
			} else if matches(p.Right()) {
				add(p.Left())
			}
		case query.In:
			if !matches(p.Expr()) {
				continue
			}
			if set, ok := p.Set().(query.Collection); ok {
				for _, item := range set.Items() {
					add(item)
				}
				continue
			}
			add(p.Set())
		}
	}
	if target := q.Target(); target != nil && target.Resource().Alias() == alias {
		for _, assignment := range target.Set() {
			if assignment.Column() == name {
				add(assignment.Value())
			}
		}
	}
	return values, literal, supplied
}
