package gpu

// Fake is a fixed Source for tests and demos. Read returns Next.
// Not safe for concurrent mutation of its fields.
type Fake struct {
	GPUName string
	Fans    int
	Next    Reading
}

func (f *Fake) Name() string  { return f.GPUName }
func (f *Fake) FanCount() int { return f.Fans }
func (f *Fake) Read() Reading { return f.Next }
