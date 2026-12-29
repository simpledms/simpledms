package tenantuser

import (
	"log"
	"net/http"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/util/e"
)

const (
	invitationPeriod = 24 * time.Hour
	trialInvitations = 5
	// Owners can switch to a paid plan themselves, so this limit is low too.
	paidInvitations = 20
)

// InvitationLimit limits how many users the owners of an organization can create in a day. Everybody
// can sign up in SaaS mode, and each new user means an email to an address of the owner's choice.
type InvitationLimit struct {
	isSaaSModeEnabled bool
}

func NewInvitationLimit(isSaaSModeEnabled bool) *InvitationLimit {
	return &InvitationLimit{isSaaSModeEnabled: isSaaSModeEnabled}
}

// Ensure counts the users in the write transaction that creates the next one, so owners cannot get
// past the limit with parallel requests. Users that were deleted since count too.
func (qq *InvitationLimit) Ensure(ctx ctxx.Context) error {
	if !qq.isSaaSModeEnabled {
		return nil
	}

	limit := trialInvitations
	switch ctx.TenantCtx().Tenant.Plan {
	case plan.Pro, plan.Unlimited:
		limit = paidInvitations
	}

	count, err := ctx.TenantCtx().TTx.User.Query().
		Where(
			user.CreatedByNotNil(),
			user.CreatedAtGT(time.Now().Add(-invitationPeriod)),
		).
		Count(schema.SkipSoftDelete(ctx))
	if err != nil {
		log.Println(err)
		return err
	}
	if count >= limit {
		return e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Your organization can create at most %d users within 24 hours. Please try again later.",
			limit,
		)
	}
	return nil
}
