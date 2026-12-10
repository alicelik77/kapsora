package application

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/notification/domain"
)

// The router of each web app, relative to the repository root.
var linkAppRouters = map[string]string{
	LinkAppBackoffice: "web/apps/backoffice/src/router.tsx",
	LinkAppProvider:   "web/apps/provider/src/App.tsx",
	LinkAppMember:     "web/apps/member/src/App.tsx",
}

var routePathPattern = regexp.MustCompile(`path:\s*'([^']*)'`)

// TestDeepLinkRoutesExistInTheWebRouters keeps every notification link on a screen that
// exists. It reads the three routers as text, the way httpx's problem catalogue test reads the
// translation file, and it walks the non-test Go code for every section a publisher passes to
// DeepLink: a section with no entry in LinkRoutes, or an entry naming a route the app does not
// declare, is a link that opens a blank page in somebody's inbox.
func TestDeepLinkRoutesExistInTheWebRouters(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	declared := map[string]map[string]bool{}
	for app, file := range linkAppRouters {
		raw, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		declared[app] = map[string]bool{}
		for _, match := range routePathPattern.FindAllStringSubmatch(string(raw), -1) {
			declared[app][match[1]] = true
		}
		if len(declared[app]) == 0 {
			t.Fatalf("%s declares no route; the router moved", file)
		}
	}
	for app, home := range LinkAppHomes {
		if !declared[app][home] {
			t.Errorf("%s has no route %s to land a link on", app, home)
		}
	}
	for section, routes := range LinkRoutes {
		for app, route := range routes {
			if !declared[app][route] {
				t.Errorf("section %q links %s to %s, which its router does not declare", section, app, route)
			}
		}
	}

	fset := token.NewFileSet()
	used := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			}
			if name != "DeepLink" {
				return true
			}
			literal, ok := call.Args[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				t.Errorf("%s: DeepLink is given a section that is not a literal; the routes cannot be checked",
					fset.Position(call.Pos()))
				return true
			}
			section, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Errorf("%s: %v", fset.Position(call.Pos()), err)
				return true
			}
			used[section] = true
			if _, known := LinkRoutes[section]; !known {
				t.Errorf("%s: DeepLink section %q has no entry in LinkRoutes", fset.Position(call.Pos()), section)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"batches", "settlements", "authorizations", "requests"} {
		if !used[section] {
			t.Errorf("no publisher links to %q any more; the walk lost its way", section)
		}
	}
}

// TestDeepLinkLandsInTheRecipientsApp is the resolution itself: one event, one screen per app.
func TestDeepLinkLandsInTheRecipientsApp(t *testing.T) {
	id := uuid.MustParse("0199bd4e-6a1e-7a9c-8f31-2b7c0d5e4a11")
	person := PersonRecipient(uuid.New())
	provider := OrganizationRecipient(uuid.New())
	payer := PayerRecipient(uuid.New())
	actor := Recipient{Type: domain.RecipientActor, ID: uuid.New()}
	cases := []struct {
		section   string
		recipient Recipient
		want      string
	}{
		{"authorizations", person, "/uye"},
		{"batches", payer, "/billing/batches/" + id.String()},
		{"batches", provider, "/portal/billing/batches/" + id.String()},
		{"settlements", provider, "/portal/billing/statement"},
		{"settlements", actor, "/billing/settlements/" + id.String()},
		{"reimbursements", person, "/uye/reimbursements/" + id.String()},
		{"requests", provider, "/portal/requests/" + id.String()},
		{"requests", person, "/uye"},
		{"medical-reports", provider, "/portal/reports/" + id.String()},
		{"bookings", person, "/uye/bookings/" + id.String()},
		{"bookings", provider, "/portal/lodging/desk"},
		{"authorizations", actor, "/worklist"},
	}
	for _, c := range cases {
		got := resolveDeepLink(DeepLink(c.section, id), c.recipient)
		if got != c.want {
			t.Errorf("%s for %s/%s = %q, want %q", c.section, c.recipient.Type, linkAppOf(c.recipient), got, c.want)
		}
		if err := domain.ScreenVariables(map[string]string{domain.VarDeepLink: got}); err != nil {
			t.Errorf("%s resolves to %q, which the catalogue refuses: %v", c.section, got, err)
		}
	}
	// A value in another shape is not rewritten: the screening decides about it.
	if got := resolveDeepLink("/unknown/"+id.String(), person); got != "/unknown/"+id.String() {
		t.Errorf("an unknown section was rewritten to %q", got)
	}
}
