package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
)

func (b *BillingGateway) currentBillingSubscription(ctx context.Context, customer, matchID string) (current, matched *stripeSubscription, err error) {
	var list struct {
		Data    []stripeSubscription `json:"data"`
		HasMore bool                 `json:"has_more"`
	}
	if err = b.request(ctx, http.MethodGet, "/v1/subscriptions", url.Values{
		"customer": {customer}, "status": {"all"}, "limit": {"100"}, "expand[]": {"data.latest_invoice"},
	}, "", &list); err != nil {
		return nil, nil, err
	}
	if list.HasMore {
		return nil, nil, fmt.Errorf("%w: billing history needs reconciliation", ErrConflict)
	}
	for i := range list.Data {
		sub := &list.Data[i]
		if sub.Customer != customer || sub.ID == "" {
			return nil, nil, fmt.Errorf("%w: invalid billing subscription", ErrConflict)
		}
		if sub.ID == matchID {
			matched = sub
		}
		if sub.Status != "canceled" && sub.Status != "incomplete_expired" {
			if current != nil {
				return nil, nil, fmt.Errorf("%w: multiple current subscriptions need reconciliation", ErrConflict)
			}
			current = sub
		}
	}
	return current, matched, nil
}

// Applies the same provider checks on a Checkout return and on signed events.
// The caller holds the workspace billing row lock.
func (b *BillingGateway) applyBillingSubscription(ctx context.Context, tx pgx.Tx, workspace string, current *stripeSubscription) error {
	if current == nil {
		if _, err := tx.Exec(ctx, `UPDATE workspace_billing SET status='canceled',cancel_at_period_end=false,updated_at=now() WHERE workspace_id=$1`, workspace); err != nil {
			return err
		}
	} else {
		plan, err := b.subscriptionPlan(*current)
		if err != nil {
			return err
		}
		start, end := current.PeriodStart, current.PeriodEnd
		if len(current.Items.Data) > 0 && start == 0 {
			start, end = current.Items.Data[0].PeriodStart, current.Items.Data[0].PeriodEnd
		}
		if start == 0 || end <= start {
			return fmt.Errorf("%w: invalid subscription period", ErrConflict)
		}
		status := billingSubscriptionStatus(current, plan)
		if _, err = tx.Exec(ctx, `UPDATE workspace_billing SET subscription_id=$2,plan_id=$3,status=$4,period_start=$5,period_end=$6,cancel_at_period_end=$7,updated_at=now() WHERE workspace_id=$1`, workspace, current.ID, plan, status, time.Unix(start, 0), time.Unix(end, 0), current.CancelAtPeriodEnd); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM billing_resource_samples WHERE workspace_id=$1 AND EXISTS(SELECT 1 FROM workspace_billing WHERE workspace_id=$1 AND status<>'active')`, workspace)
	return err
}

func billingSubscriptionStatus(current *stripeSubscription, plan string) string {
	if plan == "pro" && current.Status == "active" {
		var invoice struct {
			Status string `json:"status"`
		}
		// Basil exposes invoice status for settlement.
		if json.Unmarshal(current.LatestInvoice, &invoice) != nil || invoice.Status != "paid" {
			return "payment_pending"
		}
	}
	return current.Status
}
