package nativefield

import (
	"testing"
	"time"
)

func TestNativeCallbacksReturnWhileUIBlockedAndPreserveOrder(t *testing.T) {
	var q callbackQueue
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	result := make(chan int, 3)
	first := true
	deliver := func(fn func()) {
		if first {
			first = false
			close(entered)
			<-release
		}
		fn()
	}
	q.post(func() { result <- 1 }, deliver)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("callback worker did not start")
	}
	returned := make(chan struct{})
	go func() {
		q.post(func() { result <- 2 }, deliver)
		q.post(func() { result <- 3 }, deliver)
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("native callback blocked on UI delivery")
	}
	release <- struct{}{}
	for i := 1; i <= 3; i++ {
		select {
		case got := <-result:
			if got != i {
				t.Fatalf("callback order: got %d want %d", got, i)
			}
		case <-time.After(time.Second):
			t.Fatal("callback lost")
		}
	}
}
