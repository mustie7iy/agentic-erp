package ui

import "testing"

// TestAdminPaths: the addresses Administration's lanes (batch 123) link to
// each other and to Finance's companies by (a principal and the forms that
// assign it a role and a company, the ends of an assignment and of a
// company access, a role and its grant, a rule, an org unit, a company and
// its forms, an agent session, a recommendation, a connector, a webhook and
// a delivery, a change request, a configuration version) are the ones
// their routes are registered at (batch 123 scaffold).
func TestAdminPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"users":                {UsersPath, "/users"},
		"user":                 {UserPath("u1"), "/users/u1"},
		"new user":             {NewUserPath, "/users/new"},
		"assign a role":        {UserRolesNewPath("u1"), "/users/u1/roles/new"},
		"give a company":       {UserCompaniesNewPath("u1"), "/users/u1/companies/new"},
		"end an assignment":    {RoleAssignmentEndPath("a1"), "/role-assignments/a1/end"},
		"end a company access": {CompanyAccessEndPath("c1"), "/company-access/c1/end"},
		"roles":                {RolesPath, "/roles"},
		"role":                 {RolePath("r1"), "/roles/r1"},
		"new role":             {NewRolePath, "/roles/new"},
		"grant a permission":   {RoleGrantPath("r1"), "/roles/r1/permissions/new"},
		"SoD rules":            {SodRulesPath, "/sod-rules"},
		"SoD rule":             {SodRulePath("s1"), "/sod-rules/s1"},
		"org units":            {OrgUnitsPath, "/org-units"},
		"org unit":             {OrgUnitPath("o1"), "/org-units/o1"},
		"new org unit":         {NewOrgUnitPath, "/org-units/new"},
		"company":              {CompanyPath("e1"), "/companies/e1"},
		"new company":          {NewCompanyPath, "/companies/new"},
		"edit a company":       {CompanyEditPath("e1"), "/companies/e1/edit"},
		"agent sessions":       {AgentSessionsPath, "/agent-sessions"},
		"agent session":        {AgentSessionPath("g1"), "/agent-sessions/g1"},
		"recommendations":      {RecommendationsPath, "/recommendations"},
		"recommendation":       {RecommendationPath("x1"), "/recommendations/x1"},
		"AI policy":            {AIPolicyPath, "/ai-policy"},
		"connectors":           {ConnectorsPath, "/connectors"},
		"connector":            {ConnectorPath("n1"), "/connectors/n1"},
		"integration messages": {IntegrationMessagesPath, "/integration-messages"},
		"webhooks":             {WebhooksPath, "/webhooks"},
		"webhook":              {WebhookPath("w1"), "/webhooks/w1"},
		"delivery":             {WebhookDeliveryPath("w1", "d1"), "/webhooks/w1/deliveries/d1"},
		"change requests":      {ChangeRequestsPath, "/change-requests"},
		"change request":       {ChangeRequestPath("q1"), "/change-requests/q1"},
		"new change request":   {NewChangeRequestPath, "/change-requests/new"},
		"regression suites":    {RegressionSuitesPath, "/regression-suites"},
		"number ranges":        {NumberRangesPath, "/number-ranges"},
		"config versions":      {ConfigVersionsPath, "/config-versions"},
		"config version":       {ConfigVersionPath("v1"), "/config-versions/v1"},
		"country packs":        {CountryPacksPath, "/country-packs"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
