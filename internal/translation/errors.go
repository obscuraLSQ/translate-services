package translation

import "errors"

// ErrBatchResult means results cannot be safely mapped to the input nodes.
// It does not indicate provider quota exhaustion.
var ErrBatchResult = errors.New("invalid batch translation result")
