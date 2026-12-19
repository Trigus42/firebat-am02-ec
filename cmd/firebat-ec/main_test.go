package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadDaemonCoolingConfig(t *testing.T) {
	for _, tt := range []struct {
		name, config string
		hysteresis   int
		smoothing    float64
		stepDown     time.Duration
		interval     time.Duration
	}{
		{"legacy", `{"interval_seconds":5,"hysteresis_degrees":5,"smoothing_factor":0.3,"step_down_interval_seconds":60,"fan_curve":[{"temp_c":0,"duty_percent":25}]}`, 5, 0.3, time.Minute, 5 * time.Second},
		{"global per fan", `{"interval_seconds":5,"hysteresis_degrees":5,"smoothing_factor":0.3,"step_down_interval_seconds":60,"fans":[{"fan":1,"sensor":"cpu","fan_curve":[{"temp_c":0,"duty_percent":25}]}]}`, 5, 0.3, time.Minute, 5 * time.Second},
		{"override", `{"step_down_interval_seconds":60,"fans":[{"fan":1,"hysteresis_degrees":3,"smoothing_factor":0.5,"step_down_interval_seconds":30}]}`, 3, 0.5, 30 * time.Second, 5 * time.Second},
		{"explicit global zero", `{"hysteresis_degrees":0,"smoothing_factor":0,"step_down_interval_seconds":0,"fans":[{"fan":1}]}`, 0, 0, 0, 5 * time.Second},
		{"explicit fan zero", `{"hysteresis_degrees":5,"smoothing_factor":0.8,"step_down_interval_seconds":60,"fans":[{"fan":1,"hysteresis_degrees":0,"smoothing_factor":0,"step_down_interval_seconds":0}]}`, 0, 0, 0, 5 * time.Second},
		{"omitted", `{"fans":[{"fan":1}]}`, 2, 0.3, 0, 5 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tt.config), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadDaemonConfig(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Interval != tt.interval {
				t.Fatalf("interval %v, want %v", cfg.Interval, tt.interval)
			}
			for _, fc := range cfg.Fans {
				if fc.HysteresisDegrees != tt.hysteresis || fc.SmoothingFactor != tt.smoothing || fc.StepDownInterval != tt.stepDown {
					t.Fatalf("cooling settings: %d, %v, %v; want %d, %v, %v", fc.HysteresisDegrees, fc.SmoothingFactor, fc.StepDownInterval, tt.hysteresis, tt.smoothing, tt.stepDown)
				}
			}
		})
	}
}

func TestInvalidCoolingConfig(t *testing.T) {
	for _, config := range []string{
		`{"hysteresis_degrees":-1}`, `{"smoothing_factor":-0.1}`, `{"smoothing_factor":1}`, `{"smoothing_factor":1.1}`,
		`{"step_down_interval_seconds":-1}`, `{"step_down_interval_seconds":9223372036854775807}`,
		`{"interval_seconds":-1}`, `{"interval_seconds":9223372036854775807}`,
		`{"fans":[{"fan":1,"hysteresis_degrees":-1}]}`, `{"fans":[{"fan":1,"smoothing_factor":1}]}`,
		`{"fans":[{"fan":1,"step_down_interval_seconds":-1}]}`,
	} {
		t.Run(config, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadDaemonConfig(path, nil); err == nil {
				t.Fatalf("accepted invalid config: %s", config)
			}
		})
	}
}
