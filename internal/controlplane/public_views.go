package controlplane

import (
	"github.com/canter0/canter/internal/computeclass"
	"github.com/canter0/canter/sdk"
)

const redactedValue = "[redacted]"

func publicChange(change sdk.Change) sdk.Change {
	change.Plan.Release.ArtifactKey = ""
	change.Plan.Release.Command = publicCommand(change.Plan.Release.Command)
	change.Plan.Release.Environment = redactedEnvironment(change.Plan.Release.Environment)
	if change.Plan.Migration != nil {
		migration := *change.Plan.Migration
		migration.SQL = ""
		change.Plan.Migration = &migration
	}
	change.Operations = append([]sdk.ChangeOperation(nil), change.Operations...)
	for index := range change.Operations {
		if change.Operations[index].Failure != "" {
			change.Operations[index].Failure = publicOperationFailure(change.Operations[index].Failure)
		}
	}
	if change.Failure != "" {
		if failure, ok := computeclass.NormalizePublicFailure(change.Failure); ok {
			change.Failure = failure
		} else {
			change.Failure = "Change failed; operator inspection required"
		}
	}
	if len(change.Residuals) > 0 {
		change.Residuals = []string{"residual state requires operator inspection"}
	}
	return change
}

func publicChangeInspection(inspection ChangeInspection) ChangeInspection {
	inspection.Change = publicChange(inspection.Change)
	if inspection.Execution != nil {
		public := publicExecution(*inspection.Execution)
		inspection.Execution = &public
	}
	return inspection
}

// Execution errors can include provider responses, command output, or request
// details. Keep status visible while applying the same public failure policy
// used for operation and deployment failures.
func publicExecution(execution Execution) Execution {
	switch execution.Failure {
	case "conflict: deployment_approval_stale: change base revision is stale", "conflict: change base revision is stale":
		execution.Failure = "deployment_approval_stale"
	default:
		if execution.Failure != "" {
			execution.Failure = publicOperationFailure(execution.Failure)
		}
	}
	return execution
}

func publicInitialDeploymentExecution(execution InitialDeploymentExecution) InitialDeploymentExecution {
	if execution.Failure != "" {
		execution.Failure = publicOperationFailure(execution.Failure)
	}
	return execution
}

func publicPolicyApplyResult(result PolicyApplyResult) PolicyApplyResult {
	result.Change = publicChange(result.Change)
	if result.Execution != nil {
		public := publicExecution(*result.Execution)
		result.Execution = &public
	}
	if result.Decision.Failure != "" {
		result.Decision.Failure = "policy application failed; operator inspection required"
	}
	return result
}

func publicInitialDeployment(deployment InitialDeployment) InitialDeployment {
	deployment.Plan.Release.Command = publicCommand(deployment.Plan.Release.Command)
	deployment.Plan.Release.Environment = redactedEnvironment(deployment.Plan.Release.Environment)
	deployment.Operations = append([]InitialDeploymentOperation(nil), deployment.Operations...)
	for index := range deployment.Operations {
		if deployment.Operations[index].Failure != "" {
			deployment.Operations[index].Failure = publicOperationFailure(deployment.Operations[index].Failure)
		}
	}
	if deployment.Failure != "" {
		if failure, ok := computeclass.NormalizePublicFailure(deployment.Failure); ok {
			deployment.Failure = failure
		} else if isInitialDeploymentStaleFailure(deployment.Failure) {
			deployment.Failure = "deployment_approval_stale"
		} else {
			deployment.Failure = "initial deployment failed; operator inspection required"
		}
	}
	return deployment
}

func isInitialDeploymentStaleFailure(failure string) bool {
	switch failure {
	case "conflict: deployment_approval_stale",
		"conflict: deployment_approval_stale: deployment is not authorized for its exact digest",
		"conflict: deployment_approval_stale: deployment plan no longer matches its immutable digest",
		"conflict: deployment_approval_stale: workspace changed after the initial deployment was drafted",
		"conflict: deployment_approval_stale: deployment document digest differs from durable digest",
		"conflict: deployment is not authorized for its exact digest",
		"conflict: deployment plan no longer matches its immutable digest",
		"conflict: workspace changed after the initial deployment was drafted",
		"conflict: deployment document digest differs from durable digest":
		return true
	}
	return false
}

func publicOperationFailure(failure string) string {
	if normalized, ok := computeclass.NormalizePublicFailure(failure); ok {
		return normalized
	}
	return "operation failed; operator inspection required"
}

func redactedEnvironment(environment map[string]string) map[string]string {
	if len(environment) == 0 {
		return nil
	}
	redacted := make(map[string]string, len(environment))
	for key := range environment {
		redacted[key] = redactedValue
	}
	return redacted
}

func publicCommand(command []string) []string {
	if len(command) == 0 {
		return nil
	}
	public := make([]string, len(command))
	public[0] = command[0]
	for index := 1; index < len(command); index++ {
		public[index] = "[redacted-argument]"
	}
	return public
}
