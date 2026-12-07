package panel

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A /48 is one network's allocation: its /64s share a larger bucket, so
// rotating through them buys a guesser little.
func TestLoginLimitAggregatesIPv6By48(t *testing.T) {
	var l loginLimiter
	now := time.Now()
	for i := range loginAttemptsPer48 {
		if !l.take(addrKeys(fmt.Sprintf("2001:db8:5:%x::1", i)), now) {
			t.Fatalf("attempt %d from a fresh /64 refused", i+1)
		}
	}
	if l.take(addrKeys("2001:db8:5:ffff::1"), now) {
		t.Fatal("another /64 in the full /48 admitted")
	}
	if !l.take(addrKeys("2001:db8:6::1"), now) {
		t.Fatal("another /48 refused")
	}
	l.clear(addrKeys("2001:db8:5:ffff::1"))
	if !l.take(addrKeys("2001:db8:5:ffff::1"), now) {
		t.Fatal("a successful sign-in did not clear its /48")
	}
}

// The address table never grows past its cap, however many addresses try.
func TestLoginAddressTableStaysBounded(t *testing.T) {
	var l loginLimiter
	now := time.Now()
	for i := range maxLoginAddrs + 500 {
		l.take(addrKeys(fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255)), now)
	}
	if n := len(l.byKey); n > maxLoginAddrs {
		t.Fatalf("%d addresses held, cap %d", n, maxLoginAddrs)
	}
}

// Failed sign-ins from everywhere together are paced: past the burst an
// attempt waits for a token, and a success gives its token back.
func TestFailurePaceDelaysPastTheBurst(t *testing.T) {
	var p failurePace
	now := time.Now()
	for i := range loginFailBurst {
		if d, ok := p.reserve(now); d != 0 || !ok {
			t.Fatalf("attempt %d within the burst: wait %v ok %v", i+1, d, ok)
		}
	}
	if d, ok := p.reserve(now); d != time.Second/loginFailRate || !ok {
		t.Fatalf("first attempt past the burst: wait %v ok %v, want %v", d, ok, time.Second/loginFailRate)
	}
	p.refund()
	if d, _ := p.reserve(now); d != time.Second/loginFailRate {
		t.Fatalf("after a refund the next waits %v, want %v", d, time.Second/loginFailRate)
	}
	if d, _ := p.reserve(now.Add(time.Minute)); d != 0 {
		t.Fatalf("after the bucket refilled: waits %v", d)
	}
}

// Through the handler: past the burst a guess is answered, slowly, not
// refused.
func TestLoginPastTheBurstWaitsThenAnswers(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)
	for i := range loginFailBurst {
		f.loginFrom(fmt.Sprintf("198.51.100.%d", i), "nope")
	}
	start := time.Now()
	rec := f.loginFrom("192.0.2.77", "nope")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401 after waiting", rec.Code)
	}
	if waited := time.Since(start); waited < time.Second/loginFailRate/2 {
		t.Fatalf("answered after %v, want it paced", waited)
	}
}

// A bucket trimmed to nothing while another key refuses the attempt must not
// stay behind empty: the next prune would read its last attempt and panic.
func TestExpiredBucketBehindPruneLimitDoesNotPanic(t *testing.T) {
	var l loginLimiter
	t0 := time.Now()
	for i := range loginPrunePerCall { // fills the prune budget of a later call
		l.take(addrKeys(fmt.Sprintf("10.0.0.%d", i)), t0)
	}
	a := addrKeys("10.0.1.1")
	l.take(a, t0)
	full := addrKeys("10.0.2.1")
	for range loginAttemptsPerIP {
		l.take(full, t0.Add(10*time.Second))
	}
	later := t0.Add(loginWindow + time.Second)
	if l.take(append(a, full...), later) {
		t.Fatal("attempt counted against a full bucket admitted")
	}
	if !l.take(addrKeys("10.0.3.1"), later) {
		t.Fatal("fresh address refused")
	}
	if _, ok := l.byKey[a[0].key]; ok {
		t.Fatal("expired bucket kept")
	}
}

// Under a flood the wait never passes maxLoginWait: an attempt that would
// have to wait longer is refused without taking a token, so no backlog builds
// that a later sign-in would queue behind.
func TestFailurePaceBoundsTheBacklog(t *testing.T) {
	var p failurePace
	now := time.Now()
	accepted := 0
	for range 1000 {
		d, ok := p.reserve(now)
		if d > maxLoginWait {
			t.Fatalf("wait %v past the %v bound", d, maxLoginWait)
		}
		if ok {
			accepted++
		}
	}
	if want := loginFailBurst + int(maxLoginWait/(time.Second/loginFailRate)); accepted != want {
		t.Fatalf("%d attempts accepted at one instant, want %d", accepted, want)
	}
	// One token's time later the flood has not deepened the queue.
	if d, ok := p.reserve(now.Add(time.Second / loginFailRate)); !ok || d != maxLoginWait {
		t.Fatalf("after one interval: wait %v ok %v, want %v", d, ok, maxLoginWait)
	}
}

// An attempt the global pace refuses spends nothing of its address's budget:
// during a flood the operator retrying from their address must not lock
// themselves out for the window.
func TestPaceRefusalSpendsNoAddressBudget(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)
	for { // a flood elsewhere has used up the pace
		if _, ok := f.p.pace.reserve(f.now); !ok {
			break
		}
	}
	for range 2 * loginAttemptsPerIP {
		if rec := f.loginFrom("198.51.100.9", "hunter2"); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status %d during the flood, want 429", rec.Code)
		}
	}
	f.now = f.now.Add(15 * time.Second) // the pace refills; the address window has not passed
	if rec := f.loginFrom("198.51.100.9", "hunter2"); rec.Code != http.StatusNoContent {
		t.Fatalf("after the flood: %d, want 204", rec.Code)
	}
}

// A sign-in that fails for a reason other than the password, a database
// error here, is not a guess: it gives its pace token back, so an outage
// does not slow the sign-ins that follow it.
func TestFailedVerifyReturnsThePaceToken(t *testing.T) {
	f := newAPIFixture(t)
	if err := f.p.Store.Close(); err != nil {
		t.Fatal(err)
	}
	if rec := f.loginFrom("198.51.100.9", "hunter2"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d with the database closed, want 500", rec.Code)
	}
	if got := f.p.pace.tokens; got != loginFailBurst {
		t.Fatalf("pace holds %v tokens, want the full %v", got, float64(loginFailBurst))
	}
}
