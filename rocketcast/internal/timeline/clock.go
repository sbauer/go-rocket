package timeline

import (
	"math"

	rocket "github.com/sbauer/go-rocket"
)

// frameClock maps replay frames to playback time in seconds.
type frameClock struct {
	times    []float64
	segments []int // Increases at each cut.
	cuts     []Cut
}

// maxUnexplainedStep is how much longer a time step can be than the frame's own
// delta before it counts as a cut in the recording.
const maxUnexplainedStep = 0.05

func newFrameClock(frames []rocket.NetworkFrame) *frameClock {
	clock := &frameClock{times: make([]float64, len(frames)), segments: make([]int, len(frames))}
	for i := 1; i < len(frames); i++ {
		step := math.Max(0, float64(frames[i].Time)-float64(frames[i-1].Time))
		clock.times[i], clock.segments[i] = clock.times[i-1], clock.segments[i-1]
		if step-float64(frames[i].Delta) > maxUnexplainedStep {
			clock.segments[i]++
			clock.cuts = append(clock.cuts, Cut{Time: milliseconds(clock.times[i]), Skipped: milliseconds(step)})
			continue
		}
		clock.times[i] += step
	}
	return clock
}

// ms returns the playback time of a frame in milliseconds.
func (clock *frameClock) ms(frame int) int {
	return milliseconds(clock.times[frame])
}

// segmentEnd returns the last frame before the next cut.
func (clock *frameClock) segmentEnd(frame int) int {
	for frame+1 < len(clock.segments) && clock.segments[frame+1] == clock.segments[frame] {
		frame++
	}
	return frame
}

func milliseconds(seconds float64) int {
	return int(math.Round(seconds * 1000))
}

const (
	maxRetimedStep  = 0.3  // Longer steps say little about when a sample was taken.
	minRetimedSpeed = 300  // Slower actors give imprecise estimates.
	maxStepError    = 0.12 // Larger corrections are not timing errors.
	maxResidual     = 0.2  // Unexplained share of a movement, such as from a collision.
	clockPull       = 0.05 // How quickly corrected times return to the frame clock.
	maxShift        = 0.1
)

// sampleTimes estimates when each sample was taken, in milliseconds.
//
// A frame's time is when the recording received a sample, which varies from
// when the sample was taken. Positions and velocities agree with each other, so
// the time between two samples follows from the distance between them. Samples
// keep their order, stay within maxShift of their frames, and do not leave the
// track, which ends at end.
func sampleTimes(samples []rocket.PositionSample, clock *frameClock, end int) []int {
	times := make([]int, len(samples))
	var estimate float64
	for i, sample := range samples {
		recorded := clock.times[sample.Frame]
		if i == 0 {
			estimate = recorded
		} else {
			step := recorded - clock.times[samples[i-1].Frame]
			estimate += movementStep(samples[i-1], sample, step)
			estimate += (recorded - estimate) * clockPull
			estimate = math.Max(recorded-maxShift, math.Min(recorded+maxShift, estimate))
		}
		times[i] = milliseconds(estimate)
	}
	for i := 1; i < len(times); i++ {
		if times[i] <= times[i-1] {
			times[i] = times[i-1] + 1
		}
	}
	for i := len(times) - 1; i >= 0; i-- {
		if latest := end - (len(times) - 1 - i); times[i] > latest {
			times[i] = latest
		}
	}
	return times
}

// movementStep returns the time an actor needed to move between two samples,
// or the recorded step if the movement does not reveal it.
func movementStep(from, to rocket.PositionSample, recorded float64) float64 {
	if from.LinearVelocity == nil || to.LinearVelocity == nil || recorded > maxRetimedStep {
		return recorded
	}
	a, b := vector(*from.LinearVelocity), vector(*to.LinearVelocity)
	start, finish := vector(from.Position), vector(to.Position)
	var speed2, along, distance2 float64
	var velocity, moved [3]float64
	for i := range velocity {
		velocity[i], moved[i] = (a[i]+b[i])/2, finish[i]-start[i]
		speed2 += velocity[i] * velocity[i]
		along += velocity[i] * moved[i]
		distance2 += moved[i] * moved[i]
	}
	if speed2 < minRetimedSpeed*minRetimedSpeed {
		return recorded
	}
	step := along / speed2
	var residual2 float64
	for i := range velocity {
		difference := moved[i] - velocity[i]*step
		residual2 += difference * difference
	}
	if step <= 0 || math.Abs(step-recorded) > maxStepError || residual2 > maxResidual*maxResidual*distance2 {
		return recorded
	}
	return step
}

func vector(v rocket.Vector3f) [3]float64 {
	return [3]float64{float64(v.X), float64(v.Y), float64(v.Z)}
}
