package platform

import (
	"math"
	"testing"
)

func TestLinuxDisplayWithEnv(t *testing.T) {
	tests := []struct {
		name    string
		base    LinuxDisplay
		env     map[string]string
		want    LinuxDisplay
		wantErr bool
	}{
		{
			name: "zero defaults",
			want: LinuxDisplay{},
		},
		{
			name: "valid struct fields preserved",
			base: LinuxDisplay{
				Backend:          LinuxDRM,
				Device:           "/dev/dri/card1",
				Connector:        "HDMI-A-1",
				ScaleFactor:      1.5,
				Rotation:         90,
				GPU:              true,
				Input:            LinuxInputLibinput,
				TouchCalibration: [6]float64{1, 0, 0, 0, 1, 0},
			},
			want: LinuxDisplay{
				Backend:          LinuxDRM,
				Device:           "/dev/dri/card1",
				Connector:        "HDMI-A-1",
				ScaleFactor:      1.5,
				Rotation:         90,
				GPU:              true,
				Input:            LinuxInputLibinput,
				TouchCalibration: [6]float64{1, 0, 0, 0, 1, 0},
			},
		},
		{
			name: "env overrides struct fields",
			base: LinuxDisplay{
				Backend:     LinuxGTK,
				Device:      "/dev/dri/card0",
				ScaleFactor: 1.0,
				Rotation:    0,
				GPU:         false,
				Input:       LinuxInputLibinput,
			},
			env: map[string]string{
				"MYGO_BACKEND":       "DRM",
				"MYGO_DRM_DEVICE":    "/dev/dri/card2",
				"MYGO_DRM_CONNECTOR": "DSI-1",
				"MYGO_SCALE":         "2.5",
				"MYGO_ROTATION":      "270",
				"MYGO_DRM_GPU":       "1",
				"MYGO_INPUT":         "evdev",
			},
			want: LinuxDisplay{
				Backend:     LinuxDRM,
				Device:      "/dev/dri/card2",
				Connector:   "DSI-1",
				ScaleFactor: 2.5,
				Rotation:    270,
				GPU:         true,
				Input:       LinuxInputEvdev,
			},
		},
		{
			name: "MYGO_DRM_GPU=0 disables struct GPU",
			base: LinuxDisplay{GPU: true},
			env:  map[string]string{"MYGO_DRM_GPU": "0"},
			want: LinuxDisplay{GPU: false},
		},
		{
			name: "MYGO_GPU is ignored by DRM config",
			base: LinuxDisplay{},
			env:  map[string]string{"MYGO_GPU": "1"},
			want: LinuxDisplay{GPU: false},
		},
		{
			name:    "invalid backend in struct",
			base:    LinuxDisplay{Backend: "fbdev"},
			wantErr: true,
		},
		{
			name:    "invalid backend in env",
			env:     map[string]string{"MYGO_BACKEND": "x11"},
			wantErr: true,
		},
		{
			name:    "invalid scale in struct",
			base:    LinuxDisplay{ScaleFactor: -1},
			wantErr: true,
		},
		{
			name:    "invalid scale in env",
			env:     map[string]string{"MYGO_SCALE": "0"},
			wantErr: true,
		},
		{
			name:    "invalid rotation in struct",
			base:    LinuxDisplay{Rotation: 45},
			wantErr: true,
		},
		{
			name:    "invalid rotation in env",
			env:     map[string]string{"MYGO_ROTATION": "123"},
			wantErr: true,
		},
		{
			name:    "scale above max in struct",
			base:    LinuxDisplay{ScaleFactor: 17},
			wantErr: true,
		},
		{
			name:    "scale above max in env",
			env:     map[string]string{"MYGO_SCALE": "1e39"},
			wantErr: true,
		},
		{
			name:    "invalid gpu in env",
			env:     map[string]string{"MYGO_DRM_GPU": "maybe"},
			wantErr: true,
		},
		{
			name:    "non-finite calibration",
			base:    LinuxDisplay{TouchCalibration: [6]float64{math.NaN(), 0, 0, 0, 1, 0}},
			wantErr: true,
		},
		{
			name:    "invalid input in env",
			env:     map[string]string{"MYGO_INPUT": "tslib"},
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.base.WithEnv(func(k string) string { return tc.env[k] })
			if tc.wantErr {
				if err == nil {
					t.Fatalf("WithEnv() = %+v, nil; want error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("WithEnv() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("WithEnv() = %+v, want %+v", got, tc.want)
			}
		})
	}

	// ResolveBackend ignores bad DRM-only env vars so GTK apps keep working.
	got, err := (LinuxDisplay{}).ResolveBackend(func(k string) string {
		switch k {
		case "MYGO_BACKEND":
			return "gtk"
		case "MYGO_SCALE":
			return "bad"
		case "MYGO_ROTATION":
			return "999"
		case "MYGO_DRM_GPU":
			return "maybe"
		default:
			return ""
		}
	})
	if err != nil || got != LinuxGTK {
		t.Fatalf("ResolveBackend() = %q, %v; want %q, nil", got, err, LinuxGTK)
	}
}
