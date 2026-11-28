package metrics

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	runtimemetrics "runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// startTime is when the process started, close enough.
var startTime = time.Now()

// registerProcess registers the standard process and Go runtime metrics, with the names other exporters use.
func registerProcess() {
	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
	}

	Register("ipv4br_build_info", "The version of ipv4-br, and the Go version it was built with.", Gauge, func() []Sample {
		return []Sample{{Labels: []string{"version", version, "goversion", runtime.Version()}, Value: 1}}
	})

	Register("process_start_time_seconds", "When the process started, in seconds since 1970.", Gauge, Value(float64(startTime.Unix())))

	Register("process_cpu_seconds_total", "CPU time used by the process.", Counter, func() []Sample {
		var usage syscall.Rusage
		syscall.Getrusage(syscall.RUSAGE_SELF, &usage)

		return []Sample{{Value: seconds(usage.Utime) + seconds(usage.Stime)}}
	})

	Register("process_open_fds", "Open file descriptors.", Gauge, func() []Sample {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			return nil
		}

		// Reading the directory takes one file descriptor itself.
		return []Sample{{Value: float64(len(entries) - 1)}}
	})

	Register("process_resident_memory_bytes", "Memory in RAM, the number to compare with MemoryMax.", Gauge, func() []Sample {
		resident, err := residentMemory()
		if err != nil {
			return nil
		}

		return []Sample{{Value: float64(resident)}}
	})

	Register("process_max_fds", "The limit on open file descriptors (LimitNOFILE).", Gauge, func() []Sample {
		var limit syscall.Rlimit
		syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit)

		return []Sample{{Value: float64(limit.Cur)}}
	})

	Register("go_goroutines", "Goroutines that currently exist.", Gauge, func() []Sample {
		return []Sample{{Value: float64(runtime.NumGoroutine())}}
	})

	Register("go_gomaxprocs", "CPUs the Go runtime uses, which follows the CPU quota.", Gauge, func() []Sample {
		return []Sample{{Value: float64(runtime.GOMAXPROCS(0))}}
	})

	Register("go_memory_bytes", "Memory held by the Go runtime, the number GOMEMLIMIT limits.", Gauge, func() []Sample {
		values := readRuntime("/memory/classes/total:bytes", "/memory/classes/heap/released:bytes")

		return []Sample{{Value: float64(values[0] - values[1])}}
	})

	Register("go_gc_cycles_total", "Completed garbage collection cycles.", Counter, func() []Sample {
		return []Sample{{Value: float64(readRuntime("/gc/cycles/total:gc-cycles")[0])}}
	})
}

// readRuntime returns the values of runtime/metrics with these names.
func readRuntime(names ...string) []uint64 {
	samples := make([]runtimemetrics.Sample, len(names))
	for i, name := range names {
		samples[i].Name = name
	}

	runtimemetrics.Read(samples)

	values := make([]uint64, len(samples))
	for i, sample := range samples {
		values[i] = sample.Value.Uint64()
	}

	return values
}

// residentMemory returns the bytes of the process in RAM, from the second field of /proc/self/statm in pages.
func residentMemory() (int, error) {
	statm, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0, err
	}

	fields := strings.Fields(string(statm))
	if len(fields) < 2 {
		return 0, fmt.Errorf("unexpected /proc/self/statm: %q", statm)
	}

	pages, err := strconv.Atoi(fields[1])

	return pages * os.Getpagesize(), err
}

// seconds converts a syscall.Timeval to seconds.
func seconds(value syscall.Timeval) float64 {
	return float64(value.Sec) + float64(value.Usec)/1e6
}
