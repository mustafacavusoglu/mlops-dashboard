package cluster

import (
	"strings"

	"monitor/internal/yamlsafe"
)

// RefMarker stands in a trimmed spec for a reference that leaves it
// (templateRef, workflowTemplateRef): what runs there is not in this object.
const RefMarker = "refersOutside"

// PatchMarker is set on a trimmed workflowSpec when a podSpecPatch of the
// CronWorkflow may change the job's env (see PatchMayChangeJobEnv). The
// patch itself is not kept: it is free text, and may hold anything.
const PatchMarker = "podSpecPatchMayChangeJobEnv"

// PatchMayChangeJobEnv reports whether a podSpecPatch may change what the
// job gets for its tables. The patch (YAML or JSON) is decoded, not searched
// as text, so no escape hides a name: it may change them when it does not
// decode, holds an Argo expression ({{...}}) anywhere, or gives any
// container env or envFrom, whatever the names. A patch that only sets
// priorityClassName, nodeSelector, tolerations or resources changes no table.
func PatchMayChangeJobEnv(patch any) bool {
	if patch == nil {
		return false
	}
	text, isText := patch.(string)
	if !isText {
		return true
	}
	root, err := yamlsafe.Parse([]byte(text), maxPatch, maxPatchNodes)
	return err != nil || patchChangesEnv(root)
}

const (
	maxPatch      = 64 << 10
	maxPatchNodes = 5000
)

func patchChangesEnv(n *yamlsafe.Node) bool {
	if n == nil {
		return false
	}
	if strings.Contains(n.Value, "{{") {
		return true
	}
	if entries, err := yamlsafe.Map(n); err != nil {
		return true
	} else if entries != nil {
		for key, value := range entries {
			// a strategic-merge directive ($patch: replace, $retainKeys, $setElementOrder/...)
			// can drop or replace env without naming it
			if strings.Contains(key, "{{") || strings.HasPrefix(key, "$") {
				return true
			}
			// keys are compared without case: what reads the patch may not tell Env from env
			switch strings.ToLower(key) {
			case "containers", "initcontainers", "ephemeralcontainers":
				list, _ := yamlsafe.List(value)
				for _, item := range list {
					container, err := yamlsafe.Map(item)
					if err != nil {
						return true
					}
					for field := range container {
						if lower := strings.ToLower(field); lower == "env" || lower == "envfrom" {
							return true
						}
					}
				}
			}
		}
	}
	for _, child := range n.Content {
		if patchChangesEnv(child) {
			return true
		}
	}
	return false
}
