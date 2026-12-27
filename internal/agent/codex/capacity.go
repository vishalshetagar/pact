package codex

import (
	"context"
)

type limits struct {
	Ordinary *bool `json:"ordinaryUsageAllowed"`
	Rates    struct {
		Spend              bool `json:"spendControlReached"`
		Primary, Secondary *struct {
			Used int `json:"usedPercent"`
		}
	} `json:"rateLimits"`
}

func (l limits) capacity() string {
	if l.Ordinary != nil && !*l.Ordinary || l.Rates.Spend {
		return "exhausted"
	}
	high := -1
	if l.Rates.Primary != nil {
		high = l.Rates.Primary.Used
	}
	if l.Rates.Secondary != nil {
		high = max(high, l.Rates.Secondary.Used)
	}
	switch {
	case high < 0:
		return "unknown"
	case high >= 100:
		return "exhausted"
	case high >= 85:
		return "constrained"
	default:
		return "available"
	}
}

func ReadCapacity(ctx context.Context) (string, error) {
	a, e := openApp(ctx, "")
	if e != nil {
		return "", e
	}
	defer a.close()
	var l limits
	if e = a.call("account/rateLimits/read", fields{}, &l); e != nil {
		return "", e
	}
	return l.capacity(), nil
}
