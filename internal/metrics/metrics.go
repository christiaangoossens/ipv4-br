// Package metrics serves the statistics of the services in the Prometheus text format.
package metrics

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kind is the Prometheus type of a metric.
type Kind string

const (
	Counter Kind = "counter"
	Gauge   Kind = "gauge"
)

// Sample is one value of a metric. Labels are name and value pairs, such as "proxy", "web".
type Sample struct {
	Labels []string
	Value  float64
}

// metric is one registered metric. Collect returns its current values.
type metric struct {
	help    string
	kind    Kind
	collect func() []Sample
}

var (
	mutex      sync.Mutex
	registered = make(map[string]metric)
)

// Register adds the metric name, or replaces the one with that name. Collect is called on every scrape, so it
// must be safe for concurrent use.
func Register(name, help string, kind Kind, collect func() []Sample) {
	mutex.Lock()
	defer mutex.Unlock()

	registered[name] = metric{help: help, kind: kind, collect: collect}
}

// Value returns a single sample without labels, for Register.
func Value(value float64) func() []Sample {
	return func() []Sample { return []Sample{{Value: value}} }
}

// write writes every registered metric in the Prometheus text format, sorted by name.
func write(out io.Writer) {
	mutex.Lock()
	snapshot := maps.Clone(registered)
	mutex.Unlock()

	for _, name := range slices.Sorted(maps.Keys(snapshot)) {
		metric := snapshot[name]
		fmt.Fprintf(out, "# HELP %s %s\n# TYPE %s %s\n", name, metric.help, name, metric.kind)

		for _, sample := range metric.collect() {
			fmt.Fprintf(out, "%s%s %s\n", name, formatLabels(sample.Labels), strconv.FormatFloat(sample.Value, 'g', -1, 64))
		}
	}
}

// formatLabels returns labels as {name="value",...}, or nothing without labels.
func formatLabels(labels []string) string {
	if len(labels) == 0 {
		return ""
	}

	var pairs []string
	for i := 0; i+1 < len(labels); i += 2 {
		pairs = append(pairs, labels[i]+`="`+escaper.Replace(labels[i+1])+`"`)
	}

	return "{" + strings.Join(pairs, ",") + "}"
}

// escaper escapes a label value as the text format requires.
var escaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
