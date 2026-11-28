package metrics

import (
	"strings"
	"testing"
)

func TestWrite(t *testing.T) {
	Register("test_connections_total", "Connections.", Counter, func() []Sample {
		return []Sample{
			{Labels: []string{"proxy", "web", "protocol", "tcp"}, Value: 3},
			{Labels: []string{"proxy", `odd "name"`, "protocol", "udp"}, Value: 0.5},
		}
	})
	Register("test_limit", "Limit.", Gauge, Value(10))

	// Registering again replaces the old one.
	Register("test_limit", "Limit.", Gauge, Value(20))

	var out strings.Builder
	write(&out)

	want := `# HELP test_connections_total Connections.
# TYPE test_connections_total counter
test_connections_total{proxy="web",protocol="tcp"} 3
test_connections_total{proxy="odd \"name\"",protocol="udp"} 0.5
# HELP test_limit Limit.
# TYPE test_limit gauge
test_limit 20
`

	if !strings.Contains(out.String(), want) {
		t.Errorf("got:\n%s\nwant it to contain:\n%s", out.String(), want)
	}
}
