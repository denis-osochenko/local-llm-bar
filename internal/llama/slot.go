package llama

import "context"

type Slot struct {
	ID              int
	IsProcessing    bool
	PromptProcessed int64 // n_prompt_tokens_processed
	Decoded         int64 // next_token[0].n_decoded
}

type Source interface {
	Slots(ctx context.Context) ([]Slot, error)
	Model(ctx context.Context) (string, error) // served alias
}
