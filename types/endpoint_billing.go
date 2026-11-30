package types

import "math"

// EndpointBilling is frozen when a request starts, including for asynchronous
// settlement. A zero value belongs to historical requests and means rate 1.
type EndpointBilling struct {
	Host  string  `json:"host,omitempty"`
	Ratio float64 `json:"ratio,omitempty"`
}

func (e EndpointBilling) Multiplier() float64 {
	if e.Ratio <= 0 || math.IsNaN(e.Ratio) || math.IsInf(e.Ratio, 0) {
		return 1
	}
	return e.Ratio
}
