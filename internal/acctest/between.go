package acctest

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// BetweenPlanAndApply returns a pre-apply plan check that runs fn against the
// API after the step's plan is saved and before Terraform applies it — like a
// web UI edit landing while a saved plan (Atlantis, HCP Terraform, a merge
// request pipeline) waits to be applied. Put it LAST in ConfigPlanChecks.PreApply
// so the other checks still see the untouched plan.
//
// terraform-plugin-testing applies the very plan file it checked, without a
// new refresh: the provider must accept whatever the API answers for
// attributes the configuration leaves to the web UI.
func BetweenPlanAndApply(what string, fn func(ctx context.Context) error) plancheck.PlanCheck {
	return betweenPlanAndApply{what: what, fn: fn}
}

type betweenPlanAndApply struct {
	what string
	fn   func(ctx context.Context) error
}

func (b betweenPlanAndApply) CheckPlan(ctx context.Context, _ plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	if err := b.fn(ctx); err != nil {
		resp.Error = fmt.Errorf("%s between plan and apply: %w", b.what, err)
	}
}
