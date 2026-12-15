package web

import "testing"

// TestAdminPermissions: the permissions Administration's lanes share
// (operations.go, batch 123 scaffold) are the x-permission of the
// operations they stand for, as TestControllingPermissions holds
// Controlling's.
func TestAdminPermissions(t *testing.T) {
	ops, _ := contract(t)
	for name, tc := range map[string]struct{ permission, operation string }{
		"read the principals":      {permReadAccess, "listPrincipals"},
		"read the roles":           {permReadAccess, "listRoles"},
		"read the SoD rules":       {permReadAccess, "listSodRules"},
		"create a principal":       {permManageAccess, "createPrincipal"},
		"bind a person":            {permBindPeople, "bindPrincipal"},
		"unbind a person":          {permBindPeople, "unbindPrincipal"},
		"assign a role":            {permManageAccess, "createRoleAssignment"},
		"grant a permission":       {permManageAccess, "grantRolePermission"},
		"read the org units":       {permReadCompanies, "listOrgUnits"},
		"create an org unit":       {permManageOrg, "createOrgUnit"},
		"create a company":         {permManageOrg, "createLegalEntity"},
		"read the change requests": {permReadConfig, "listChangeRequests"},
		"read a change request":    {permReadConfig, "getChangeRequest"},
		"read the country packs":   {permReadConfig, "listCountryPacks"},
		"read the connectors":      {permReadConnectors, "listConnectors"},
		"read the webhooks":        {permReadWebhooks, "listWebhookSubscriptions"},
		"read the agent sessions":  {permReadRecommendations, "listAgentSessions"},
		"read the recommendations": {permReadRecommendations, "listRecommendations"},
		"read the config versions": {permReadConfigVersions, "listConfigVersions"},
		"read the number ranges":   {permReadConfigVersions, "listNumberRanges"},
		"propose a change":         {permChangeReqPropose, "createChangeRequest"},
		"activate a change":        {permChangeReqActivate, "activateChangeRequest"},
		"capture a suite":          {permChangeReqSuites, "createRegressionSuite"},
		"read the AI policy":       {permAgentAdminPolicyRead, "getAiPolicy"},
		"change the AI policy":     {permAgentAdminPolicyManage, "updateAiPolicy"},
		"create a connector":       {permConnManage, "createConnector"},
		"create a webhook":         {permHookManage, "createWebhookSubscription"},
		"read the background jobs": {permReadOperations, "listOperations"},
		"cancel a background job":  {permCancelOperations, "cancelOperation"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ops[tc.operation].Permission; got != tc.permission {
				t.Errorf("%s: got %q, want %q", tc.operation, got, tc.permission)
			}
		})
	}
}
