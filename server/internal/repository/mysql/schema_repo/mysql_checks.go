package schema_repo

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type mysqlCheck struct {
	clause   string
	enforced bool
}

// 只格式化受管 CHECK 的词法形式，保留实际表达式的每个布尔分组和字符串字面量。
var checkSQLToken = regexp.MustCompile("'(?:''|[^'])*'|`[^`]*`|[a-zA-Z_][a-zA-Z_0-9]*|[0-9]+|>=|<=|<>|!=" + `|\S`)

func checkTokens(expr string) string {
	tokens := checkSQLToken.FindAllString(expr, -1)
	out := tokens[:0]
	for i, token := range tokens {
		if strings.EqualFold(token, "_utf8mb4") && i+1 < len(tokens) && strings.HasPrefix(tokens[i+1], "'") {
			continue
		}
		if !strings.HasPrefix(token, "'") {
			token = strings.ToLower(strings.Trim(token, "`"))
		}
		out = append(out, token)
	}
	return strings.Join(out, " ")
}

// MySQL / seekdb 会给谓词加括号；seekdb 还会把 BETWEEN 展开为两个比较。
// 仅从受控 DDL 构造这些渲染形式，不剥除实际 CHECK 上可能改变优先级的括号。
var managedCheckPredicate = regexp.MustCompile(`\b[a-z_]+ (?:= '[^']*'|> [0-9]+|IS (?:NOT )?NULL|BETWEEN [0-9]+ AND [0-9]+)`)
var managedCheckLiteral = regexp.MustCompile("'(?:''|[^'])*'")

func matchesMySQLCheck(want, actual string) bool {
	got := checkTokens(actual)
	for _, expandBetween := range []bool{false, true} {
		rendered := managedCheckPredicate.ReplaceAllStringFunc(want, func(predicate string) string {
			p := strings.Fields(predicate)
			if expandBetween && p[1] == "BETWEEN" {
				return "((" + p[0] + " >= " + p[2] + ") AND (" + p[0] + " <= " + p[4] + "))"
			}
			return "(" + predicate + ")"
		})
		// DDL 的 CHECK (...) 外层可能由 metadata 的展示层省略。
		for _, allowed := range []string{want, rendered} {
			// MySQL information_schema can serialize the delimiters of an introduced string as backslash-quote.
			escaped := managedCheckLiteral.ReplaceAllStringFunc(allowed, func(literal string) string {
				return `_utf8mb4\'` + literal[1:len(literal)-1] + `\'`
			})
			for _, form := range []string{allowed, escaped} {
				if got == checkTokens(form) || got == checkTokens(form[1:len(form)-1]) {
					return true
				}
			}
		}
	}
	return false
}

func planMySQLChecks(want, actual mysqlTable, modified []string, version int64) (drop, restore []string, err error) {
	for name, check := range want.checks {
		old, present := actual.checks[name]
		if present && (!old.enforced || !matchesMySQLCheck(check.clause, old.clause)) {
			return nil, nil, fmt.Errorf("%w: check %s.%s", ErrSchemaIncompatible, want.name, name)
		}
		expr := " " + checkTokens(check.clause) + " "
		referencedText, changing := false, false
		for column, spec := range want.columns {
			if spec.collation != "" && strings.Contains(expr, " "+column+" ") {
				referencedText = true
				changing = changing || slices.Contains(modified, column)
			}
		}
		if present && !changing {
			continue
		}
		if !present && (!referencedText || version == 0) {
			return nil, nil, fmt.Errorf("%w: missing check %s.%s", ErrSchemaIncompatible, want.name, name)
		}
		alter := "ALTER TABLE " + want.name + " "
		if present {
			drop = append(drop, alter+"DROP CHECK "+name)
		}
		restore = append(restore, alter+"ADD CONSTRAINT "+name+" CHECK "+check.clause)
	}
	return drop, restore, nil
}
