package users

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func probeStore(t *testing.T) (*Store, string) {
	p := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, p
}

func blob(n int) []byte { return []byte(`{"x":"` + strings.Repeat("a", n) + `"}`) }

// Lead 5: PutChat quota scan cost vs stored bytes, and effect on another user's auth lookup.
func TestProbeLead5(t *testing.T) {
	s, _ := probeStore(t)
	a, _, _ := s.Create("a", nil)
	b, _, _ := s.Create("b", nil)
	stored := 0
	for _, mb := range []int{8, 32, 64} {
		for stored < mb {
			if _, err := s.PutChat(a.ID, "c"+string(rune('a'+stored/8)), 1, blob(8<<20)); err != nil {
				t.Fatal(err)
			}
			stored += 8
		}
		t0 := time.Now()
		_, err := s.PutChat(a.ID, "tiny", 2, blob(100))
		t.Logf("stored=%dMB tiny PutChat took %v err=%v", mb, time.Since(t0), err)
	}
	// baseline B lookup
	t0 := time.Now()
	for i := 0; i < 20; i++ {
		s.ByID(b.ID)
	}
	base := time.Since(t0) / 20
	// B lookup latency while 8 goroutines hammer tiny PUTs for A (bounded 3s)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := int64(3); ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				s.PutChat(a.ID, "tiny", i+int64(g)*1000000, blob(100))
			}
		}(g)
	}
	time.Sleep(200 * time.Millisecond)
	var worst, sum time.Duration
	n := 0
	end := time.Now().Add(3 * time.Second)
	for time.Now().Before(end) {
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
	t.Logf("LEAD5 user B ByID: baseline=%v ; under 8 tiny-PUT goroutines (A holds 64MB): mean=%v worst=%v over %d calls", base, sum/time.Duration(n), worst, n)
}

// Lead 4: memory materialised by one pull of a page.
func TestProbeLead4(t *testing.T) {
	s, _ := probeStore(t)
	a, _, _ := s.Create("a", nil)
	for i := 0; i < 8; i++ {
		if _, err := s.PutChat(a.ID, "c"+string(rune('a'+i)), 1, blob(16<<20)); err != nil {
			t.Fatal(err)
		}
	}
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	items, _, _, err := s.ChatsSince(a.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&m1)
	tot := 0
	for _, it := range items {
		tot += len(it.Data)
	}
	t.Logf("LEAD4 stored 128MB; one ChatsSince returned %d items, %dMB payload; TotalAlloc delta=%dMB (before JSON encode)", len(items), tot>>20, (m1.TotalAlloc-m0.TotalAlloc)>>20)
}

// Lead 6: ByID latency vs usage rows for the same user.
func TestProbeLead6(t *testing.T) {
	s, _ := probeStore(t)
	u, _, _ := s.Create("a", nil)
	o, _, _ := s.Create("other", nil)
	rows := 0
	for _, target := range []int{1000, 10000, 100000} {
		tx, _ := s.db.Begin()
		for ; rows < target; rows++ {
			tx.Exec(`INSERT INTO usage(user_id,ts,model,input_tokens,output_tokens) VALUES(?,?,?,?,?)`, u.ID, time.Now().Unix(), "m", 1, 1)
		}
		tx.Commit()
		t0 := time.Now()
		for i := 0; i < 10; i++ {
			s.ByID(u.ID)
		}
		own := time.Since(t0) / 10
		t0 = time.Now()
		for i := 0; i < 10; i++ {
			s.ByID(o.ID)
		}
		t.Logf("LEAD6 rows=%d: ByID(attacker)=%v ByID(other user, no rows)=%v", target, own, time.Since(t0)/10)
	}
}

// Lead 7: usage.model persistence is unbounded by length.
func TestProbeLead7(t *testing.T) {
	s, p := probeStore(t)
	u, _, _ := s.Create("a", nil)
	for _, n := range []int{1 << 10, 1 << 20, 8 << 20} {
		before := fsize(p) + fsize(p+"-wal")
		s.RecordUsage(u.ID, strings.Repeat("m", n), 0, 0)
		var l int
		s.db.QueryRow(`SELECT LENGTH(model) FROM usage ORDER BY rowid DESC LIMIT 1`).Scan(&l)
		t.Logf("LEAD7 model len=%d stored len=%d db+wal growth=%d bytes", n, l, fsize(p)+fsize(p+"-wal")-before)
	}
}

func fsize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}
