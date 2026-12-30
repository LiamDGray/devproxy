// Command loadtest sends concurrent HTTP requests at a URL and prints a summary.
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	url := flag.String("url", "", "URL to load")
	concurrency := flag.Int("concurrency", 20, "concurrent workers")
	duration := flag.Duration("duration", 10*time.Second, "load duration")
	timeout := flag.Duration("timeout", 5*time.Second, "per-request timeout")
	flag.Parse()
	if *url == "" || *concurrency < 1 || *duration <= 0 {
		fmt.Fprintln(os.Stderr, "usage: loadtest -url URL [-concurrency N] [-duration D] [-timeout D]")
		os.Exit(2)
	}

	transport := &http.Transport{
		MaxIdleConns:        *concurrency * 2,
		MaxIdleConnsPerHost: *concurrency,
		DisableCompression:  true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Timeout: *timeout, Transport: transport}

	var requests, failures, badStatus, bytesRead int64
	var statusMu sync.Mutex
	statuses := make(map[int]int64)
	var latencyMu sync.Mutex
	latencies := make([]time.Duration, 0, 1024)

	start := time.Now()
	deadline := start.Add(*duration)
	var wg sync.WaitGroup
	for worker := 0; worker < *concurrency; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			localLatencies := make([]time.Duration, 0, 256)
			for time.Now().Before(deadline) {
				requestStart := time.Now()
				resp, err := client.Get(*url)
				if err != nil {
					atomic.AddInt64(&failures, 1)
					continue
				}
				n, copyErr := io.Copy(io.Discard, resp.Body)
				closeErr := resp.Body.Close()
				elapsed := time.Since(requestStart)
				atomic.AddInt64(&requests, 1)
				atomic.AddInt64(&bytesRead, n)
				if copyErr != nil || closeErr != nil {
					atomic.AddInt64(&failures, 1)
				}
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					atomic.AddInt64(&badStatus, 1)
				}
				localLatencies = append(localLatencies, elapsed)
				statusMu.Lock()
				statuses[resp.StatusCode]++
				statusMu.Unlock()
			}
			latencyMu.Lock()
			latencies = append(latencies, localLatencies...)
			latencyMu.Unlock()
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	fmt.Printf("url=%s elapsed=%s concurrency=%d\n", *url, elapsed.Round(time.Millisecond), *concurrency)
	fmt.Printf("requests=%d failures=%d bad_status=%d bytes=%d\n", requests, failures, badStatus, bytesRead)
	if elapsed > 0 {
		fmt.Printf("throughput=%.1f req/s\n", float64(requests)/elapsed.Seconds())
	}
	for _, code := range sortedStatuses(statuses) {
		fmt.Printf("status_%d=%d\n", code, statuses[code])
	}
	if len(latencies) == 0 {
		fmt.Println("p50=0s p90=0s p95=0s p99=0s max=0s")
	} else {
		fmt.Printf("p50=%s p90=%s p95=%s p99=%s max=%s\n",
			percentile(latencies, 50).Round(time.Microsecond),
			percentile(latencies, 90).Round(time.Microsecond),
			percentile(latencies, 95).Round(time.Microsecond),
			percentile(latencies, 99).Round(time.Microsecond),
			latencies[len(latencies)-1].Round(time.Microsecond))
	}
	if failures > 0 || badStatus > 0 || requests == 0 {
		os.Exit(1)
	}
}

func percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	index := (p*len(sorted)+99)/100 - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func sortedStatuses(statuses map[int]int64) []int {
	codes := make([]int, 0, len(statuses))
	for code := range statuses {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	return codes
}
