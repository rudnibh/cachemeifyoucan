package cache

import (
	"math"
	"time"
)

var Policies = []string{"none", "fifo", "lru", "lfu", "cost", "cost-per-byte", "greedydual-size", "dependency", "predicted", "adaptive"}

type Entry struct {
	Key              string    `json:"key"`
	Checksum         string    `json:"checksum"`
	Size             int64     `json:"size"`
	Created          time.Time `json:"created"`
	LastAccess       time.Time `json:"last_access"`
	Frequency        int       `json:"frequency"`
	ComputeSeconds   float64   `json:"compute_seconds"`
	ReadSeconds      float64   `json:"read_seconds"`
	WriteSeconds     float64   `json:"write_seconds"`
	Dependencies     []string  `json:"dependencies"`
	InputHashes      []string  `json:"input_hashes"`
	ReuseProbability float64   `json:"reuse_probability"`
	Utility          float64   `json:"utility"`
	Priority         float64   `json:"priority"`
	Operation        string    `json:"operation"`
}
type Context struct {
	Now       time.Time
	Queued    map[string]int
	Pressure  float64
	Inflation float64
	Model     *Predictor
}
type Policy interface {
	Name() string
	Score(*Entry, Context) float64
	Admit(*Entry, Context) bool
}
type policy string

func NewPolicy(name string) (Policy, bool) {
	for _, n := range Policies {
		if n == name {
			return policy(name), true
		}
	}
	return nil, false
}
func (p policy) Name() string { return string(p) }
func (p policy) Admit(e *Entry, c Context) bool {
	if p == "none" {
		return false
	}
	if p == "adaptive" {
		return e.ComputeSeconds > e.ReadSeconds+e.WriteSeconds*c.Pressure
	}
	return true
}
func (p policy) Score(e *Entry, c Context) float64 {
	size := math.Max(1, float64(e.Size))
	switch p {
	case "none":
		return 0
	case "fifo":
		return float64(e.Created.UnixNano())
	case "lru":
		return float64(e.LastAccess.UnixNano())
	case "lfu":
		return float64(e.Frequency)
	case "cost":
		return e.ComputeSeconds
	case "cost-per-byte":
		return e.ComputeSeconds / size
	case "greedydual-size":
		return e.Priority
	case "dependency":
		return float64(c.Queued[e.Key]) + 1/(1+math.Max(0, c.Now.Sub(e.LastAccess).Seconds()))
	case "predicted":
		return c.Model.Predict(e, c)
	default:
		e.ReuseProbability = c.Model.Predict(e, c)
		return e.ReuseProbability * math.Max(0, e.ComputeSeconds-e.ReadSeconds-e.WriteSeconds*c.Pressure) / size * (1 + math.Log1p(float64(c.Queued[e.Key])))
	}
}

// Online logistic regression labels are settled only after the observation horizon.
// Pending feature vectors are snapshots, so neither scoring nor training sees future data.
type observation struct {
	Key      string
	At       int
	Features [4]float64
	Reused   bool
}
type Predictor struct {
	Weights [4]float64
	Samples int
	Tick    int
	Pending []observation
	Horizon int
}

func features(e *Entry, c Context) [4]float64 {
	return [4]float64{1, math.Min(5, math.Log1p(float64(e.Frequency))), 1 / (1 + math.Max(0, c.Now.Sub(e.LastAccess).Seconds())/30), math.Min(5, float64(c.Queued[e.Key]))}
}
func sigmoid(w, x [4]float64) float64 {
	s := 0.
	for i := range w {
		s += w[i] * x[i]
	}
	return 1 / (1 + math.Exp(-math.Max(-30, math.Min(30, s))))
}
func (p *Predictor) Predict(e *Entry, c Context) float64 {
	if p.Samples < 32 {
		return math.Min(.95, .15+.12*math.Log1p(float64(e.Frequency))+.4/(1+math.Max(0, c.Now.Sub(e.LastAccess).Seconds())/30)+.1*float64(c.Queued[e.Key]))
	}
	return sigmoid(p.Weights, features(e, c))
}
func (p *Predictor) Observe(key string, e *Entry, c Context) {
	p.Tick++
	h := p.Horizon
	if h == 0 {
		h = 32
	}
	next := p.Pending[:0]
	for _, o := range p.Pending {
		if o.Key == key {
			o.Reused = true
		}
		if p.Tick-o.At >= h {
			label := 0.
			if o.Reused {
				label = 1
			}
			err := label - sigmoid(p.Weights, o.Features)
			for j := range p.Weights {
				p.Weights[j] += .03 * (err*o.Features[j] - .001*p.Weights[j])
			}
			p.Samples++
		} else {
			next = append(next, o)
		}
	}
	p.Pending = append(next, observation{key, p.Tick, features(e, c), false})
}
