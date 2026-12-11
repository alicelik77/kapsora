package application

import (
	"strings"

	"github.com/google/uuid"

	"github.com/celikbros/kapsora/internal/notification/domain"
)

// The three web applications a notification's link can open, and where each is mounted. A
// link is read by one recipient, and the recipient opens one app: a member reads it in the
// member app, a provider organization in the provider portal, the payer's own staff in the
// back office. A link that named a screen only some other app has was a link to a blank page.
const (
	LinkAppBackoffice = "backoffice"
	LinkAppProvider   = "provider"
	LinkAppMember     = "member"
)

// LinkAppMounts is the path each app is served under (internal/app/server/assets.go and the
// apps' vite `base`). The back office is the site root.
var LinkAppMounts = map[string]string{
	LinkAppBackoffice: "",
	LinkAppProvider:   "/portal",
	LinkAppMember:     "/uye",
}

// LinkAppHomes is where a recipient lands when their app has no screen for the section the
// event is about. It is a page every holder of that app can open, never an error page.
var LinkAppHomes = map[string]string{
	LinkAppBackoffice: "/worklist",
	LinkAppProvider:   "/",
	LinkAppMember:     "/",
}

// LinkRoutes says, for every section a publisher names through DeepLink, which route of which
// app shows it. The routes are spelled exactly as the apps' routers declare them, including the
// parameter name, so TestDeepLinkRoutesExistInTheWebRouters can find each one; a `$` segment is
// replaced by the record's id, and a route without one is a list screen the record appears on.
var LinkRoutes = map[string]map[string]string{
	"requests": {
		LinkAppBackoffice: "/requests/$requestId",
		LinkAppProvider:   "/requests/$requestId",
	},
	"claims": {
		LinkAppBackoffice: "/claims/$claimId",
		LinkAppProvider:   "/claims/$claimId",
	},
	"medical-reports": {
		LinkAppBackoffice: "/medical-reports/$reportId",
		LinkAppProvider:   "/reports/$reportId",
	},
	"batches": {
		LinkAppBackoffice: "/billing/batches/$batchId",
		LinkAppProvider:   "/billing/batches/$batchId",
	},
	// The provider portal has no settlement screen of its own: the settlements of a provider
	// are rows of its account statement.
	"settlements": {
		LinkAppBackoffice: "/billing/settlements/$settlementId",
		LinkAppProvider:   "/billing/statement",
	},
	"reimbursements": {
		LinkAppBackoffice: "/billing/reimbursements/$reimbursementId",
		LinkAppMember:     "/reimbursements/$reimbursementId",
	},
	"bookings": {
		LinkAppBackoffice: "/lodging/bookings/$bookingId",
		LinkAppProvider:   "/lodging/desk",
		LinkAppMember:     "/bookings/$bookingId",
	},
	// No app has an authorization screen. A member is shown what an authorization holds on the
	// home page, as the reserved part of each right, so the member's link lands there.
	"authorizations": {},
}

// linkAppOf is the app a recipient reads a notification in.
func linkAppOf(r Recipient) string {
	switch {
	case r.App != "":
		return r.App
	case r.Type == domain.RecipientPerson:
		return LinkAppMember
	case r.Type == domain.RecipientOrganization:
		return LinkAppProvider
	default:
		return LinkAppBackoffice
	}
}

// resolveDeepLink turns the section link DeepLink built ("/{section}/{id}") into the path of
// the screen the recipient's own app shows it on. A value in any other shape is returned as it
// came, for the screening the publish path applies to every variable to judge.
func resolveDeepLink(link string, r Recipient) string {
	parts := strings.Split(strings.TrimPrefix(link, "/"), "/")
	if len(parts) != 2 {
		return link
	}
	routes, known := LinkRoutes[parts[0]]
	if !known {
		return link
	}
	if _, err := uuid.Parse(parts[1]); err != nil {
		return link
	}
	app := linkAppOf(r)
	route, ok := routes[app]
	if !ok {
		route = LinkAppHomes[app]
	}
	segments := strings.Split(strings.TrimPrefix(route, "/"), "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, "$") {
			segments[i] = parts[1]
		}
	}
	path := LinkAppMounts[app]
	if joined := strings.Join(segments, "/"); joined != "" {
		path += "/" + joined
	}
	return path
}
