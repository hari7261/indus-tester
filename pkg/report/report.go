// Package report generates JSON and HTML reports from run results.
package report

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"time"

	"github.com/indus-tester/indus-tester/pkg/metrics"
	"github.com/indus-tester/indus-tester/pkg/threshold"
)

// Report is the final run report.
type Report struct {
	RunID      string              `json:"run_id"`
	PlanName   string              `json:"plan_name"`
	State      string              `json:"state"`
	StartTime  time.Time           `json:"start_time"`
	EndTime    time.Time           `json:"end_time"`
	Duration   string              `json:"duration"`
	Summary    metrics.Snapshot    `json:"summary"`
	Thresholds []threshold.Result  `json:"thresholds"`
	Agents     []AgentContribution `json:"agents"`
	TimeSeries []TimeSeriesPoint   `json:"time_series,omitempty"`
}

// AgentContribution shows per-agent stats.
type AgentContribution struct {
	AgentID   string `json:"agent_id"`
	TotalReqs int64  `json:"total_requests"`
	TotalErrs int64  `json:"total_errors"`
	ActiveVUs int32  `json:"active_vus"`
}

// TimeSeriesPoint represents a 1s metric snapshot.
type TimeSeriesPoint struct {
	Timestamp  time.Time `json:"timestamp"`
	RPS        float64   `json:"rps"`
	P95Ms      float64   `json:"p95_ms"`
	ErrorRatio float64   `json:"error_ratio"`
	ActiveVUs  int32     `json:"active_vus"`
}

// WriteJSON writes the report as JSON.
func WriteJSON(w io.Writer, r *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// WriteHTML writes the report as HTML.
func WriteHTML(w io.Writer, r *Report) error {
	return htmlTmpl.Execute(w, r)
}

// NsToMs converts nanoseconds to milliseconds.
func NsToMs(ns int64) float64 {
	return float64(ns) / 1e6
}

var funcMap = template.FuncMap{
	"nsToMs": NsToMs,
	"fmtDur": func(d string) string { return d },
	"pct":    func(f float64) string { return fmt.Sprintf("%.2f%%", f*100) },
	"fmtF":   func(f float64) string { return fmt.Sprintf("%.2f", f) },
}

var htmlTmpl = template.Must(template.New("report").Funcs(funcMap).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>INDUS Tester Report — {{.RunID}}</title>
<style>
  :root { --bg: #0d1117; --fg: #c9d1d9; --accent: #58a6ff; --green: #3fb950; --red: #f85149; --border: #30363d; --card: #161b22; }
  * { margin: 0; padding: 0; box-sizing: border-box; }
  body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, monospace; background: var(--bg); color: var(--fg); padding: 2rem; }
  h1 { color: var(--accent); margin-bottom: 0.5rem; }
  h2 { color: var(--accent); margin: 1.5rem 0 0.5rem; border-bottom: 1px solid var(--border); padding-bottom: 0.3rem; }
  .meta { color: #8b949e; margin-bottom: 1rem; }
  .state-passed { color: var(--green); font-weight: bold; }
  .state-failed { color: var(--red); font-weight: bold; }
  table { width: 100%; border-collapse: collapse; margin: 0.5rem 0 1rem; background: var(--card); border-radius: 6px; overflow: hidden; }
  th, td { text-align: left; padding: 0.5rem 1rem; border-bottom: 1px solid var(--border); }
  th { background: var(--border); color: var(--accent); font-size: 0.85rem; text-transform: uppercase; }
  .pass { color: var(--green); } .fail { color: var(--red); }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 1rem; margin: 1rem 0; }
  .card { background: var(--card); border: 1px solid var(--border); border-radius: 8px; padding: 1rem; }
  .card .label { font-size: 0.75rem; color: #8b949e; text-transform: uppercase; }
  .card .value { font-size: 1.5rem; font-weight: bold; margin-top: 0.25rem; }
</style>
</head>
<body>
<h1>INDUS Tester Report</h1>
<p class="meta">Run: <strong>{{.RunID}}</strong> | Plan: <strong>{{.PlanName}}</strong> | Duration: {{.Duration}}</p>
<p>State: <span class="{{if eq .State "finished"}}state-passed{{else}}state-failed{{end}}">{{.State}}</span></p>

<h2>Summary</h2>
<div class="grid">
  <div class="card"><div class="label">Total Requests</div><div class="value">{{.Summary.TotalReqs}}</div></div>
  <div class="card"><div class="label">Total Errors</div><div class="value">{{.Summary.TotalErrs}}</div></div>
  <div class="card"><div class="label">RPS</div><div class="value">{{fmtF .Summary.RPS}}</div></div>
  <div class="card"><div class="label">Error Ratio</div><div class="value">{{pct .Summary.ErrorRatio}}</div></div>
  <div class="card"><div class="label">p50</div><div class="value">{{fmtF (nsToMs .Summary.P50Ns)}} ms</div></div>
  <div class="card"><div class="label">p90</div><div class="value">{{fmtF (nsToMs .Summary.P90Ns)}} ms</div></div>
  <div class="card"><div class="label">p95</div><div class="value">{{fmtF (nsToMs .Summary.P95Ns)}} ms</div></div>
  <div class="card"><div class="label">p99</div><div class="value">{{fmtF (nsToMs .Summary.P99Ns)}} ms</div></div>
</div>

<h2>Per-Scenario</h2>
<table>
<tr><th>Scenario</th><th>Requests</th><th>Errors</th><th>RPS</th><th>Error%</th><th>p50</th><th>p90</th><th>p95</th><th>p99</th></tr>
{{range $name, $b := .Summary.ByScenario}}
<tr>
  <td>{{$name}}</td><td>{{$b.TotalReqs}}</td><td>{{$b.TotalErrs}}</td>
  <td>{{fmtF $b.RPS}}</td><td>{{pct $b.ErrorRatio}}</td>
  <td>{{fmtF (nsToMs $b.P50Ns)}} ms</td><td>{{fmtF (nsToMs $b.P90Ns)}} ms</td>
  <td>{{fmtF (nsToMs $b.P95Ns)}} ms</td><td>{{fmtF (nsToMs $b.P99Ns)}} ms</td>
</tr>
{{end}}
</table>

<h2>Per-Step</h2>
<table>
<tr><th>Step</th><th>Requests</th><th>Errors</th><th>RPS</th><th>Error%</th><th>p50</th><th>p90</th><th>p95</th><th>p99</th></tr>
{{range $name, $b := .Summary.ByStep}}
<tr>
  <td>{{$name}}</td><td>{{$b.TotalReqs}}</td><td>{{$b.TotalErrs}}</td>
  <td>{{fmtF $b.RPS}}</td><td>{{pct $b.ErrorRatio}}</td>
  <td>{{fmtF (nsToMs $b.P50Ns)}} ms</td><td>{{fmtF (nsToMs $b.P90Ns)}} ms</td>
  <td>{{fmtF (nsToMs $b.P95Ns)}} ms</td><td>{{fmtF (nsToMs $b.P99Ns)}} ms</td>
</tr>
{{end}}
</table>

<h2>Thresholds</h2>
<table>
<tr><th>Metric</th><th>Condition</th><th>Actual</th><th>Result</th></tr>
{{range .Thresholds}}
<tr>
  <td>{{.Metric}}{{if .Scenario}} ({{.Scenario}}){{end}}</td>
  <td>{{.Condition}}</td>
  <td>{{fmtF .Actual}}</td>
  <td class="{{if .Passed}}pass{{else}}fail{{end}}">{{if .Passed}}PASS{{else}}FAIL{{end}}</td>
</tr>
{{end}}
</table>

<h2>Agent Contributions</h2>
<table>
<tr><th>Agent</th><th>Requests</th><th>Errors</th><th>Active VUs</th></tr>
{{range .Agents}}
<tr><td>{{.AgentID}}</td><td>{{.TotalReqs}}</td><td>{{.TotalErrs}}</td><td>{{.ActiveVUs}}</td></tr>
{{end}}
</table>

<footer style="margin-top:2rem;color:#8b949e;font-size:0.8rem;">Generated by INDUS Tester</footer>
</body>
</html>`))
