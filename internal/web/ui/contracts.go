package ui

// Purchase contracts: the list, a contract with its schedule lines and their call-off, its form, its release and termination (batch 118, lane contracts; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Contract.

// ContractsPath is the contracts' list, NewContractPath the form of a new
// one.
const (
	ContractsPath   = purchasingPath + "/contracts"
	NewContractPath = ContractsPath + "/new"
)

// ContractPath is a contract's page.
func ContractPath(id string) string { return ContractsPath + "/" + id }
