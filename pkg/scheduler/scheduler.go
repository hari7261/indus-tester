// Package scheduler computes target VU counts at time T for each load profile.
package scheduler

import (
	"math"
	"time"

	"github.com/indus-tester/indus-tester/pkg/plan"
)

// TargetVUs returns the desired VU count at elapsed time t for the given profile and total duration.
func TargetVUs(profile plan.ProfileSpec, totalDuration time.Duration, elapsed time.Duration) int {
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > totalDuration {
		elapsed = totalDuration
	}

	progress := float64(elapsed) / float64(totalDuration) // 0.0 → 1.0

	switch profile.Type {
	case plan.ProfileConstant:
		return profile.VUs

	case plan.ProfileRampUp:
		delta := float64(profile.EndVU - profile.StartVU)
		return profile.StartVU + int(math.Round(delta*progress))

	case plan.ProfileRampDown:
		delta := float64(profile.StartVU - profile.EndVU)
		return profile.StartVU - int(math.Round(delta*progress))

	case plan.ProfileStep:
		stepDur := totalDuration / 4 // default 4 steps
		if profile.StepDuration != "" {
			if d, err := time.ParseDuration(profile.StepDuration); err == nil && d > 0 {
				stepDur = d
			}
		}
		steps := int(elapsed / stepDur)
		return profile.StartVU + steps*profile.StepVUs

	case plan.ProfileSpike:
		spikeAt := totalDuration / 2 // default: midpoint
		if profile.SpikeAt != "" {
			if d, err := time.ParseDuration(profile.SpikeAt); err == nil && d > 0 {
				spikeAt = d
			}
		}
		spikeDur := 10 * time.Second // default spike width
		if profile.SpikeDuration != "" {
			if d, err := time.ParseDuration(profile.SpikeDuration); err == nil && d > 0 {
				spikeDur = d
			}
		}
		if elapsed >= spikeAt && elapsed < spikeAt+spikeDur {
			return profile.SpikeVUs
		}
		return profile.BaseVUs

	default:
		return 0
	}
}

// VUSchedule represents a timed sequence of desired VU counts.
type VUSchedule struct {
	Entries []VUEntry
}

// VUEntry is a point-in-time VU target.
type VUEntry struct {
	At       time.Duration
	TargetVU int
}

// ComputeSchedule pre-computes the VU schedule at 1s resolution.
func ComputeSchedule(profile plan.ProfileSpec, totalDuration time.Duration) VUSchedule {
	var schedule VUSchedule
	for t := time.Duration(0); t <= totalDuration; t += time.Second {
		schedule.Entries = append(schedule.Entries, VUEntry{
			At:       t,
			TargetVU: TargetVUs(profile, totalDuration, t),
		})
	}
	return schedule
}

// SplitVUs divides a target VU count across n agents as evenly as possible.
func SplitVUs(target int, agents int) []int {
	if agents <= 0 {
		return nil
	}
	base := target / agents
	remainder := target % agents
	result := make([]int, agents)
	for i := range result {
		result[i] = base
		if i < remainder {
			result[i]++
		}
	}
	return result
}
