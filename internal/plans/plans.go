package plans

import "time"

const oneDay = 24 * time.Hour

// Plan is what an account gets when it starts a plan; its values are copied into the account's subscription row.
type Plan struct {
	Name              string
	StorageLimitBytes int64
	Length            time.Duration
}

// Trial is the free plan whose cloud copy is removed some time after it ends.
var Trial = Plan{Name: "trial", StorageLimitBytes: 100 << 20, Length: 14 * oneDay}

// Beta is the plan every invited tester starts with, long enough that it never ends by itself.
var Beta = Plan{Name: "beta", StorageLimitBytes: 5 << 30, Length: 36500 * oneDay}

// All lists every plan an account can be moved to.
var All = []Plan{Trial, Beta}
