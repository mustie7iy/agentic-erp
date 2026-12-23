package integration

// OrderBatch lets a test take fewer open sales orders over per run than
// the 5,000 the product owner set, to see the rest wait for the next run.
var OrderBatch = &orderBatch
