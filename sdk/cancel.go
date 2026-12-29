package sdk

// Cancel is the name of the action that closes a record that nobody will finish. Unlike [Deletion], it keeps the hours,
// the files, and the history, and unlike the final status it does not say that the work was delivered. The open parts
// close too. It receives the value "why", which may be empty, and "ends", which also stops the repetition of the
// record. The record gets a [Status] with Aside.
const Cancel = "cancel"

// MaxCancelWhy is how long the reason of a [Cancel] is.
const MaxCancelWhy = 500

// cancelTexts are those of a kind of record with the action [Cancel].
var cancelTexts = []string{"cancel", "cancel_help", "cancel_parts", "cancel_question", "cancel_turn", "cancel_turns"}
