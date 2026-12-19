package fancontrol

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"
)

type testFan struct {
	duty   int
	err    error
	auto   bool
	writes int
}

func (f *testFan) SetDuty(duty int) error {
	f.writes++
	if f.err != nil {
		return f.err
	}
	f.duty = duty
	return nil
}
func (f *testFan) SetAuto() error { f.auto = true; return nil }

type testSensor struct {
	temp   int
	err    error
	cancel context.CancelFunc
}

func (s *testSensor) ReadCelsius() (int, error) {
	if s.cancel != nil {
		s.cancel()
	}
	return s.temp, s.err
}

func (d *Daemon) updateFanAt(state *fanState, fc *FanConfig, at time.Time) {
	d.updateFan(state, fc, func() time.Time { return at })
}

func coolingFixture() (*Daemon, *FanConfig, *fanState, *testFan, *testSensor) {
	fan := &testFan{}
	sensor := &testSensor{}
	fc := &FanConfig{
		Name: "fan1", Fan: fan, Sensor: sensor,
		Curve:             []CurvePoint{{0, 25}, {65, 25}, {80, 60}, {90, 100}},
		HysteresisDegrees: 5, StepDownInterval: time.Minute,
	}
	return NewDaemon(Config{}, slog.New(slog.NewTextHandler(io.Discard, nil))), fc, &fanState{lastDuty: -1}, fan, sensor
}

func TestCoolingHysteresisAndSeparateInterval(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	start := time.Unix(1000, 0)
	for _, step := range []struct {
		seconds int
		temp    int
		want    int
	}{
		{0, 80, 60},  // Initialization is not delayed.
		{5, 79, 60},  // Small decreases remain inside the hysteresis band.
		{10, 75, 60}, // At exactly 5C colder, the cooling curve still equals the held duty.
		{15, 74, 60},
		{74, 74, 60}, // Not yet a full minute of lower cooling demand.
		{75, 74, 57}, // Exactly a minute: cooling curve at 79C.
		{80, 70, 57},
		{139, 70, 57},
		{140, 70, 48}, // Each successful decrease requires another interval.
	} {
		sensor.temp = step.temp
		d.updateFanAt(state, fc, start.Add(time.Duration(step.seconds)*time.Second))
		if fan.duty != step.want {
			t.Fatalf("at %ds, %dC: duty %d, want %d", step.seconds, step.temp, fan.duty, step.want)
		}
	}
}

func TestReheatingResetsCoolingDelay(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	start := time.Unix(1000, 0)
	for _, step := range []struct {
		seconds int
		temp    int
		want    int
	}{
		{0, 80, 60}, {5, 70, 60}, {60, 75, 60}, // Reenter the hysteresis band.
		{65, 70, 60}, {124, 70, 60}, {125, 70, 48},
		{130, 90, 100}, // Heating increases immediately, regardless of the delay.
		{135, 70, 100}, {194, 70, 100}, {195, 70, 48},
	} {
		sensor.temp = step.temp
		d.updateFanAt(state, fc, start.Add(time.Duration(step.seconds)*time.Second))
		if fan.duty != step.want {
			t.Fatalf("at %ds: duty %d, want %d", step.seconds, fan.duty, step.want)
		}
	}
}

func TestSmoothingNeverDelaysHeating(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	fc.SmoothingFactor = 0.8
	start := time.Unix(1000, 0)
	sensor.temp = 50
	d.updateFanAt(state, fc, start)
	sensor.temp = 90
	d.updateFanAt(state, fc, start.Add(5*time.Second))
	if fan.duty != 100 {
		t.Fatalf("raw 90C with smoothed %.1fC: duty %d, want 100", state.smoothedTemp, fan.duty)
	}
	if math.Abs(state.smoothedTemp-58) > 1e-9 {
		t.Fatalf("smoothed temperature %v, want 58", state.smoothedTemp)
	}
}

func TestCoolingNeverDropsBelowRawRequirement(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	fc.SmoothingFactor = 0.8
	fc.HysteresisDegrees = 0
	fc.StepDownInterval = 0
	start := time.Unix(1000, 0)
	sensor.temp = 50
	d.updateFanAt(state, fc, start)
	sensor.temp = 90
	d.updateFanAt(state, fc, start.Add(time.Second))
	sensor.temp = 80
	d.updateFanAt(state, fc, start.Add(2*time.Second))
	if fan.duty != 60 {
		t.Fatalf("raw 80C needs 60%% despite cooler average, got %d", fan.duty)
	}
}

func TestHeatingSpikeDoesNotBypassHysteresis(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	fc.SmoothingFactor = 0.8
	fc.StepDownInterval = 0
	start := time.Unix(1000, 0)
	for i, temp := range []int{50, 80, 79, 75, 74} {
		sensor.temp = temp
		d.updateFanAt(state, fc, start.Add(time.Duration(i)*time.Second))
		want := []int{25, 60, 60, 60, 57}[i]
		if fan.duty != want {
			t.Fatalf("reading %dC: duty %d, want %d", temp, fan.duty, want)
		}
	}
}

func TestCoolingTimeMeasuredAfterObservation(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	start := time.Unix(1000, 0)
	sensor.temp = 80
	d.updateFanAt(state, fc, start)
	sensor.temp = 70
	observed := start.Add(5 * time.Second)
	sensor.cancel = func() { observed = start.Add(55 * time.Second) }
	d.updateFan(state, fc, func() time.Time { return observed })
	sensor.cancel = nil
	d.updateFanAt(state, fc, start.Add(65*time.Second))
	if fan.duty != 60 {
		t.Fatalf("decreased after only 10s of observed cooling: %d", fan.duty)
	}
	d.updateFanAt(state, fc, start.Add(115*time.Second))
	if fan.duty != 48 {
		t.Fatalf("duty %d, want 48 after observed minute", fan.duty)
	}
}

func TestCoolingOffsetPreservesCustomCurveDutyFloor(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	fc.Curve = []CurvePoint{{0, 25}, {60, 100}, {70, 60}, {75, 40}, {90, 100}}
	fc.StepDownInterval = 0
	start := time.Unix(1000, 0)
	sensor.temp = 90
	d.updateFanAt(state, fc, start)
	sensor.temp = 70
	d.updateFanAt(state, fc, start.Add(time.Second))
	if fan.duty != 60 {
		t.Fatalf("custom curve raw requirement 60%%, got %d", fan.duty)
	}
}

func TestDisabledCoolingControls(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	fc.HysteresisDegrees, fc.StepDownInterval = 0, 0
	start := time.Unix(1000, 0)
	sensor.temp = 80
	d.updateFanAt(state, fc, start)
	sensor.temp = 70
	d.updateFanAt(state, fc, start.Add(time.Second))
	if fan.duty != 36 {
		t.Fatalf("duty %d, want 36 without cooling controls", fan.duty)
	}
}

func TestHeldDutyReasserted(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	start := time.Unix(1000, 0)
	sensor.temp = 80
	d.updateFanAt(state, fc, start)
	fan.duty = 10 // Simulate another process changing the hardware.
	sensor.temp = 79
	d.updateFanAt(state, fc, start.Add(5*time.Second))
	if fan.duty != 60 || fan.writes != 2 {
		t.Fatalf("held duty was not reasserted: %+v", fan)
	}
}

func TestFailuresResetCoolingDelay(t *testing.T) {
	for _, kind := range []string{"sensor", "write"} {
		t.Run(kind, func(t *testing.T) {
			d, fc, state, fan, sensor := coolingFixture()
			start := time.Unix(1000, 0)
			sensor.temp = 80
			d.updateFanAt(state, fc, start)
			sensor.temp = 70
			d.updateFanAt(state, fc, start.Add(5*time.Second))
			failure := errors.New("hardware failure")
			if kind == "sensor" {
				sensor.err = failure
			} else {
				fan.err = failure
			}
			d.updateFanAt(state, fc, start.Add(65*time.Second))
			if fan.duty != 60 || state.lastDuty != 60 {
				t.Fatalf("failure changed applied duty: %+v, %+v", fan, state)
			}
			sensor.err, fan.err = nil, nil
			d.updateFanAt(state, fc, start.Add(70*time.Second))
			if fan.duty != 60 {
				t.Fatal("decreased before fresh cooling interval")
			}
			d.updateFanAt(state, fc, start.Add(130*time.Second))
			if fan.duty != 48 {
				t.Fatalf("duty %d, want 48 after recovery", fan.duty)
			}
		})
	}
}

func TestFansHaveIndependentCoolingState(t *testing.T) {
	d, fc, state, fan, sensor := coolingFixture()
	_, other, otherState, otherFan, otherSensor := coolingFixture()
	start := time.Unix(1000, 0)
	sensor.temp, otherSensor.temp = 80, 80
	d.updateFanAt(state, fc, start)
	d.updateFanAt(otherState, other, start)
	sensor.temp = 70
	d.updateFanAt(state, fc, start.Add(5*time.Second))
	d.updateFanAt(otherState, other, start.Add(5*time.Second))
	d.updateFanAt(state, fc, start.Add(65*time.Second))
	d.updateFanAt(otherState, other, start.Add(65*time.Second))
	if fan.duty != 48 || otherFan.duty != 60 {
		t.Fatalf("independent duties = %d, %d; want 48, 60", fan.duty, otherFan.duty)
	}
}

func TestRunAppliesInitialDutyAndRestoresAutomatic(t *testing.T) {
	_, fc, _, fan, sensor := coolingFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sensor.temp, sensor.cancel = 90, cancel
	d := NewDaemon(Config{Fans: []FanConfig{*fc}, Interval: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := d.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error: %v", err)
	}
	if fan.duty != 100 || !fan.auto {
		t.Fatalf("startup duty and automatic restoration: %+v", fan)
	}
}
