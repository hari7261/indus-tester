package metrics

import (
	"math"
	"sync"
)

// hdrHistogram is a simple HDR (High Dynamic Range) histogram implementation
// that provides O(1) recording and accurate percentile computation.
// It uses logarithmic bucketing with sub-bucket precision.
type hdrHistogram struct {
	mu                          sync.RWMutex
	lowestTrackable             int64
	highestTrackable            int64
	significantFigures          int
	counts                      []int64
	totalCount                  int64
	unitMagnitude               int64
	subBucketCount              int32
	subBucketHalfCount          int32
	subBucketMask               int64
	subBucketHalfCountMagnitude int32
	bucketCount                 int32
	minValue                    int64
	maxValue                    int64
	totalValue                  int64
}

func newHDRHistogram(lowest, highest int64, sigFigs int) *hdrHistogram {
	if lowest < 1 {
		lowest = 1
	}
	if sigFigs < 1 {
		sigFigs = 1
	}
	if sigFigs > 5 {
		sigFigs = 5
	}

	largestValueWithSingleUnitResolution := 2 * math.Pow(10, float64(sigFigs))
	subBucketCountMagnitude := int32(math.Ceil(math.Log2(largestValueWithSingleUnitResolution)))
	subBucketHalfCountMagnitude := subBucketCountMagnitude
	if subBucketHalfCountMagnitude < 1 {
		subBucketHalfCountMagnitude = 1
	}
	subBucketCount := int32(math.Pow(2, float64(subBucketHalfCountMagnitude+1)))
	subBucketHalfCount := subBucketCount / 2
	subBucketMask := int64(subBucketCount-1) << int64(unitMag(lowest))

	// Determine bucket count
	smallestUntrackable := int64(subBucketCount) << int64(unitMag(lowest))
	bucketsNeeded := int32(1)
	for smallestUntrackable <= highest {
		if smallestUntrackable > math.MaxInt64/2 {
			bucketsNeeded++
			break
		}
		smallestUntrackable <<= 1
		bucketsNeeded++
	}

	countsLen := int(bucketsNeeded+1) * int(subBucketHalfCount+1)
	if countsLen < 1024 {
		countsLen = 1024
	}

	return &hdrHistogram{
		lowestTrackable:             lowest,
		highestTrackable:            highest,
		significantFigures:          sigFigs,
		counts:                      make([]int64, countsLen),
		unitMagnitude:               int64(unitMag(lowest)),
		subBucketCount:              subBucketCount,
		subBucketHalfCount:          subBucketHalfCount,
		subBucketMask:               subBucketMask,
		subBucketHalfCountMagnitude: subBucketHalfCountMagnitude,
		bucketCount:                 bucketsNeeded,
		minValue:                    math.MaxInt64,
		maxValue:                    0,
	}
}

func unitMag(lowest int64) int {
	unitMagnitude := int(math.Floor(math.Log2(float64(lowest))))
	if unitMagnitude < 0 {
		unitMagnitude = 0
	}
	return unitMagnitude
}

// RecordValue records a value in the histogram.
func (h *hdrHistogram) RecordValue(value int64) {
	if value < 0 {
		value = 0
	}
	if value > h.highestTrackable {
		value = h.highestTrackable
	}

	idx := h.countsIndex(value)
	h.mu.Lock()
	if idx >= 0 && idx < len(h.counts) {
		h.counts[idx]++
		h.totalCount++
		h.totalValue += value
		if value < h.minValue {
			h.minValue = value
		}
		if value > h.maxValue {
			h.maxValue = value
		}
	}
	h.mu.Unlock()
}

// ValueAtPercentile returns the value at the given percentile (0-100).
func (h *hdrHistogram) ValueAtPercentile(percentile float64) int64 {
	if percentile > 100 {
		percentile = 100
	}
	if percentile < 0 {
		percentile = 0
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	if h.totalCount == 0 {
		return 0
	}

	countAtPercentile := int64(math.Ceil((percentile / 100.0) * float64(h.totalCount)))
	if countAtPercentile < 1 {
		countAtPercentile = 1
	}

	var cumulative int64
	for i := 0; i < len(h.counts); i++ {
		cumulative += h.counts[i]
		if cumulative >= countAtPercentile {
			return h.valueFromIndex(i)
		}
	}

	return h.maxValue
}

// Min returns the minimum recorded value.
func (h *hdrHistogram) Min() int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.totalCount == 0 {
		return 0
	}
	return h.minValue
}

// Max returns the maximum recorded value.
func (h *hdrHistogram) Max() int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.maxValue
}

// Mean returns the mean of all recorded values.
func (h *hdrHistogram) Mean() float64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.totalCount == 0 {
		return 0
	}
	return float64(h.totalValue) / float64(h.totalCount)
}

func (h *hdrHistogram) countsIndex(value int64) int {
	bucketIdx := h.getBucketIndex(value)
	subBucketIdx := h.getSubBucketIndex(value, bucketIdx)
	return h.countsArrayIndex(bucketIdx, subBucketIdx)
}

func (h *hdrHistogram) getBucketIndex(value int64) int {
	pow2Ceil := int64(1)
	for pow2Ceil <= value {
		if pow2Ceil > math.MaxInt64/2 {
			break
		}
		pow2Ceil <<= 1
	}
	bits := 64 - leadingZeros(pow2Ceil)
	baseBucket := bits - int(h.subBucketHalfCountMagnitude) - 1 - int(h.unitMagnitude)
	if baseBucket < 0 {
		return 0
	}
	return baseBucket
}

func (h *hdrHistogram) getSubBucketIndex(value int64, bucket int) int {
	return int(value >> (int64(bucket) + h.unitMagnitude))
}

func (h *hdrHistogram) countsArrayIndex(bucket, subBucket int) int {
	idx := (bucket+1)<<int(h.subBucketHalfCountMagnitude) + subBucket - int(h.subBucketHalfCount)
	if idx < 0 {
		return 0
	}
	if idx >= len(h.counts) {
		return len(h.counts) - 1
	}
	return idx
}

func (h *hdrHistogram) valueFromIndex(idx int) int64 {
	// Reconstruct approximate bucket and sub-bucket from index
	bucket := (idx >> int(h.subBucketHalfCountMagnitude)) - 1
	if bucket < 0 {
		bucket = 0
	}
	subBucket := idx - ((bucket + 1) << int(h.subBucketHalfCountMagnitude)) + int(h.subBucketHalfCount)
	if subBucket < 0 {
		subBucket = 0
	}
	return int64(subBucket) << (int64(bucket) + h.unitMagnitude)
}

func leadingZeros(x int64) int {
	if x <= 0 {
		return 64
	}
	n := 0
	for x > 0 {
		x >>= 1
		n++
	}
	return 64 - n
}
