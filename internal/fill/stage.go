package fill

import "context"

// Stage is what a fill that opens a page waits for, which can take long enough
// that a person is told.
type Stage int

const (
	// StageFilling is a fill of a page that is there, as any fill is.
	StageFilling Stage = iota
	// StageStarting is a wait for a browser that was started on the page.
	StageStarting
	// StageOpening is a wait for the opened page to load.
	StageOpening
	// StageLooking is a wait for a sign-in form on the loaded page.
	StageLooking
)

type stageKey struct{}

// WithStage has a fill tell tell of each stage it comes to, and of the host of
// the page it opens. tell is called from the goroutine of the fill.
func WithStage(ctx context.Context, tell func(Stage, string)) context.Context {
	return context.WithValue(ctx, stageKey{}, tell)
}

// AtStage tells the caller of a fill, if it asked, that the fill came to stage.
func AtStage(ctx context.Context, stage Stage, host string) {
	if tell, ok := ctx.Value(stageKey{}).(func(Stage, string)); ok {
		tell(stage, host)
	}
}
