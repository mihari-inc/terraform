package framework

// UIOwnedNote ends the description of an Optional+Computed attribute that,
// when unset, is left to the web UI and never sent: its value may change
// between plan and apply, so a plan that updates the object does not predict
// it.
const UIOwnedNote = " While it is unset, a plan that changes other arguments shows it as `(known after apply)`: " +
	"the apply keeps the value the web UI holds at that time."
