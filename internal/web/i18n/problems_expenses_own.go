package i18n

// ExpOwnProblems are the problem codes the employee's own expense pages
// explain in their own words (lane scrpur; ADR-0052 §8), beside the
// payables' own.
var ExpOwnProblems = map[string]Key{
	"payables.not_an_employee":          ExpOwnProblemNotEmployee,
	"payables.employee_assigned":        ExpEmployeeProblemAssigned,
	"payables.person_assigned":          ExpEmployeeProblemPerson,
	"payables.expense_employee_invalid": ExpEmployeeProblemInvalid,
	"payables.expense_employee_removed": ExpEmployeeProblemRemoved,
	"request.version_mismatch":          ExpEmployeeProblemVersion,
}
