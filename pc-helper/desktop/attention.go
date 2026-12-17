package main

import (
	"sync"
	"time"
)

// An attention event contains no user data. Only the native window code
// decides whether this instance is actually minimized.
func attentionHandler(now func() time.Time, flash func()) func(...interface{}) {
	var mu sync.Mutex
	var next time.Time
	return func(data ...interface{}) {
		if len(data) != 0 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		at := now()
		if at.Before(next) {
			return
		}
		next = at.Add(5 * time.Second)
		flash()
	}
}

func networkAttention() func(...interface{}) {
	return attentionHandler(time.Now, flashMinimized)
}
