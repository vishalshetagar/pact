package project

import (
	"time"
)

const (
	MaxBytes = 12 << 20
	MaxFiles = 3000
	LeaseTTL = 30 * time.Second
)
