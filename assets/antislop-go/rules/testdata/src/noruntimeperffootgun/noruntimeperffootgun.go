package noruntimeperffootgun

import (
	"net/http"
	"runtime"
	"runtime/metrics"
)

func BadPerf(w http.ResponseWriter) {
	runtime.GOMAXPROCS(runtime.NumCPU()) // want `do not call runtime\.GOMAXPROCS\(runtime\.NumCPU\(\)\)`
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)                   // want `runtime\.ReadMemStats triggers a Stop-The-World pause`
	w.Header().Set("Transfer-Encoding", "chunked") // want `do not manually set Transfer-Encoding: chunked`
}

func GoodPerf(w http.ResponseWriter) {
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
}
