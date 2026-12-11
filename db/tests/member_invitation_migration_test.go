package dbtests

import (
	"context"
	"testing"

	"github.com/celikbros/kapsora/internal/platform/dbmigrate"
	"github.com/celikbros/kapsora/internal/platform/dbtest"
)

func TestMemberInvitationUpgradeFromCurrentSchema(t *testing.T) {
	h := dbtest.NewAtVersion(t, 75)
	tenant := h.CreateTenant("MEMBER_INVITE_UPGRADE")
	ctx := context.Background()
	var id string
	err := h.Admin.QueryRow(ctx, `INSERT INTO iam.tenant_invitation(tenant_id,contact_cipher,contact_hash,proof_digest,expires_at)
 VALUES($1,decode('aa','hex'),decode(repeat('bb',32),'hex'),decode(repeat('cc',32),'hex'),clock_timestamp()+interval '1 day') RETURNING id`, tenant).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	st, err := dbmigrate.UpTo(h.AdminURL, 76)
	if err != nil || st.Version != 76 || st.Dirty {
		t.Fatalf("upgrade: %+v %v", st, err)
	}
	var purpose, channel, status string
	err = h.Admin.QueryRow(ctx, `SELECT purpose,delivery_channel,status FROM iam.tenant_invitation WHERE id=$1`, id).Scan(&purpose, &channel, &status)
	if err != nil {
		t.Fatal(err)
	}
	if purpose != "GENERAL" || channel != "EMAIL" || status != "PENDING" {
		t.Fatalf("ordinary invitation changed: %s %s %s", purpose, channel, status)
	}
}
