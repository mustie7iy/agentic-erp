package ui

// Purchasing's analysis: the spend by supplier and month, under and off contract, and the suppliers' delivery performance (batch 118, lane spend; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Spend.

// SpendPath is the spend's dashboard.
const SpendPath = purchasingPath + "/spend"

// DeliveryPerformancePath is the suppliers' delivery performance.
const DeliveryPerformancePath = purchasingPath + "/delivery-performance"
