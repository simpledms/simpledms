package server

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entx"
)

// The label names a device in the list of its user. Other users do not see that list, and a lost
// secret is replaced by revoking the credential and creating one with the same label.
func TestWebDAVLabelIsUniqueAmongActiveCredentialsOfOneUser(t *testing.T) {
	h := newActionTestHarness(t)
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	sam, tenantx := signUpAccount(t, h, "sam-label@example.com")
	uma, _ := signUpAccount(t, h, "uma-label@example.com")
	create := func(accountx *entmain.Account, username string) (*entmain.WebDAVCredential, error) {
		return h.mainDB.ReadWriteConn.WebDAVCredential.Create().
			SetAccountID(accountx.ID).SetTenantID(tenantx.ID).
			SetSpacePublicID(entx.NewCIText("alpha")).SetLabel("Scanner").
			SetUsername(username).SetSecretSalt("salt").SetSecretHash("hash").
			Save(ctx)
	}

	first, err := create(sam, "sam1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := create(uma, "uma1"); err != nil {
		t.Errorf("same label of another user: %v", err)
	}
	if _, err := create(sam, "sam2"); !entmain.IsConstraintError(err) {
		t.Errorf("second active credential with the label: %v", err)
	}
	first.Update().SetRevokedAt(time.Now()).ExecX(ctx)
	if _, err := create(sam, "sam3"); err != nil {
		t.Errorf("label of a revoked credential: %v", err)
	}
}
