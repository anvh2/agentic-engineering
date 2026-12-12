package collaboration

// Bounds enforced by collaboration. MCP may pre-check them but collaboration is authoritative.
const (
	MaxMessageBytes        = 16 << 10
	MaxSummaryBytes        = 4 << 10
	MaxIdempotencyKeyBytes = 128
	DefaultReadLimit       = 50
	MaxReadLimit           = 200
	MaxReadPageBytes       = 64 << 10
)
