package clipboard

import "context"

// Clipboard abstracts OS-specific text clipboard reading, writing, and change watching.
type Clipboard interface {
	ReadText() (string, error)
	WriteText(text string) error
	Watch(ctx context.Context, onChange func()) error
}
