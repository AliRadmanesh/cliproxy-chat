package users

import (
	"encoding/json"
	"runtime"
	"sync"
	"testing"
	"time"
)

// Lead 4: peak heap for 1 vs 4 parallel pulls, including the JSON encode the handler does.
func TestProbeLead4Parallel(t *testing.T) {
	s, _ := probeStore(t)
	a, _, _ := s.Create("a", nil)
	for i := 0; i < 8; i++ {
		s.PutChat(a.ID, "c"+string(rune('a'+i)), 1, blob(16<<20))
	}
	for _, par := range []int{1, 4} {
		runtime.GC()
		stop := make(chan struct{})
		var peak uint64
		done := make(chan struct{})
		go func() {
			defer close(done)
			var m runtime.MemStats
			for {
				select {
				case <-stop:
					return
				default:
				}
				runtime.ReadMemStats(&m)
				if m.HeapInuse > peak {
					peak = m.HeapInuse
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		var wg sync.WaitGroup
		for i := 0; i < par; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				items, _, _, _ := s.ChatsSince(a.ID, 0)
				json.Marshal(map[string]any{"items": items})
			}()
		}
		wg.Wait()
		close(stop)
		<-done
		t.Logf("LEAD4 stored=128MB parallel=%d peak HeapInuse=%dMB", par, peak>>20)
	}
}

// Lead 5: victim latency vs attacker concurrency (A holds 64MB).
func TestProbeLead5Scale(t *testing.T) {
	s, _ := probeStore(t)
	a, _, _ := s.Create("a", nil)
	b, _, _ := s.Create("b", nil)
	for i := 0; i < 8; i++ {
		s.PutChat(a.ID, "c"+string(rune('a'+i)), 1, blob(8<<20))
	}
	for _, g := range []int{1, 8, 32} {
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for k := 0; k < g; k++ {
			wg.Add(1)
			go func(k int) {
				defer wg.Done()
				for i := int64(2); ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					s.PutChat(a.ID, "tiny", i+int64(k)*1000000, blob(100))
				}
			}(k)
		}
		time.Sleep(300 * time.Millisecond)
		var worst, sum time.Duration
		n := 0
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
			t1 := time.Now()
			s.ByID(b.ID)
			d := time.Since(t1)
			sum += d
			n++
			if d > worst {
				worst = d
			}
		}
		close(stop)
		wg.Wait()
		t.Logf("LEAD5 attacker goroutines=%d (64MB stored): victim ByID mean=%v worst=%v n=%d", g, sum/time.Duration(n), worst, n)
	}
}
