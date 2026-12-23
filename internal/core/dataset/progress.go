package dataset

// Phase identifies what a streaming export is doing when it reports progress.
type Phase int

const (
	PhaseQuerying Phase = iota
	PhaseWriting
	PhaseFinishing
)

func (p Phase) String() string {
	switch p {
	case PhaseQuerying:
		return "querying"
	case PhaseWriting:
		return "writing"
	case PhaseFinishing:
		return "finishing"
	default:
		return "unknown"
	}
}

// Progress is one streaming progress report: the current phase and the
// number of rows delivered so far. Rows never decreases within a stream.
type Progress struct {
	Phase Phase
	Rows  int64
}

// ProgressFunc receives progress reports from Stream. Nil reports nothing.
type ProgressFunc func(Progress)

func emitProgress(fn ProgressFunc, p Progress) {
	if fn != nil {
		fn(p)
	}
}
