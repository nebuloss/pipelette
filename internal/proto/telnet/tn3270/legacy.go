package tn3270

import "github.com/nebuloss/pipelette/internal/form/ibm3270"

// The 3270 data stream moved to form/ibm3270 (the device). These names
// stay for the web terminal's tests (admin/termclient), until they use
// form/ibm3270 themselves; nothing else should.
var (
	ParseInput         = ibm3270.ParseInput
	ReadPartitionQuery = ibm3270.ReadPartitionQuery
	CapsOf             = ibm3270.CapsOf
)
