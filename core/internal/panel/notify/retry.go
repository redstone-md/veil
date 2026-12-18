package notify

import "time"

// retryDelays is how long a failed delivery waits before each retry. After
// the last one fails the delivery is given up, six attempts in all over
// about 15 hours.
var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour}

// NextRetry returns when to retry a delivery whose attempt number made (1
// for the first) failed at now, or nil when it is to be given up.
func NextRetry(made int, now time.Time) *time.Time {
	if made < 1 || made > len(retryDelays) {
		return nil
	}
	t := now.Add(retryDelays[made-1])
	return &t
}
