package hls

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	cudaList   = "[h264_nvenc @ 1234] [ GPU #0 - < NVIDIA GeForce RTX 4090 > has Compute SM 8.9 ]\r\n"
	vulkanList = "[Vulkan @ 5678]     0: Intel(R) UHD Graphics 770 (integrated) (0xa780)\r\n" +
		"[Vulkan @ 5678]     1: NVIDIA GeForce RTX 4090 (discrete) (0x2684)\r\n"
	uuidFailure = "[Vulkan @ 5678] GPU listing:\r\n" + vulkanList + "[Vulkan @ 5678] Unable to find device by given UUID!\r\n"
)

func TestMatchingNVIDIA(t *testing.T) {
	t.Parallel()
	const model = "NVIDIA GeForce RTX 4090"
	second := strings.Replace(cudaList, "#0", "#1", 1)
	other := strings.Replace(vulkanList, model, "NVIDIA GeForce RTX 3080", 1)
	for _, tc := range []struct{ name, cuda, vulkan, want string }{
		{"integrated first", cudaList, vulkanList, model},
		{"different cards in different orders", cudaList + strings.Replace(second, "4090", "3080", 1), other + vulkanList, model},
		{"only the second CUDA card matches", second, vulkanList, ""},
		{"two identical CUDA cards", cudaList + second, vulkanList, ""},
		{"two identical Vulkan cards", cudaList, vulkanList + vulkanList, ""},
		{"name is a substring", cudaList, strings.Replace(vulkanList, "4090", "4090 Ti", 1), ""},
		{"substring and exact match", cudaList, strings.Replace(vulkanList, "4090", "4090 Ti", 1) + vulkanList, ""},
		{"different cards", cudaList, other, ""},
		{"missing CUDA list", "", vulkanList, ""},
		{"missing Vulkan list", cudaList, "", ""},
		{"option separator", strings.Replace(cudaList, "4090", "4090,x=1", 1), strings.Replace(vulkanList, "4090", "4090,x=1", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := matchingNVIDIA(tc.cuda, tc.vulkan); got != tc.want {
				t.Errorf("matched %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNVIDIAToneMappingRetry(t *testing.T) {
	t.Parallel()
	const model = "NVIDIA GeForce RTX 4090"
	for _, tc := range []struct {
		name, system, firstError string
		rejectNamed, older       bool
		wantList, wantRetry, ok  bool
	}{
		{"derivation works", "windows", "", false, false, false, false, true},
		{"Windows UUID mismatch", "windows", uuidFailure, false, false, true, true, true},
		{"older driver FFmpeg", "windows", uuidFailure, false, true, true, true, true},
		{"Linux", "linux", uuidFailure, false, false, false, false, false},
		{"other failure", "windows", "GPU listing:\n" + vulkanList + "libplacebo failed", false, false, false, false, false},
		{"truncated list", "windows", vulkanList + "Unable to find device by given UUID!", false, false, false, false, false},
		{"ambiguous", "windows", strings.Replace(uuidFailure, vulkanList, vulkanList+vulkanList, 1), false, false, true, false, false},
		{"conversion still fails", "windows", uuidFailure, true, false, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ffmpeg := fixtureFFmpeg(t, "nvenc-list", cudaList)
			hw := Hardware{Method: "cuda", Encoders: []string{"h264_nvenc"}}
			m := &Manager{system: tc.system, ffmpeg: ffmpeg, can: capabilities{filters: []string{"libplacebo"}}}
			if tc.older {
				hw.FFmpeg, m.ffmpeg = ffmpeg, "unused"
			}
			var probes [][]string
			m.run = func(ctx context.Context, args []string) (time.Duration, error) {
				if path, _ := ctx.Value(ffmpegKey{}).(string); path != hw.FFmpeg {
					t.Fatalf("wrong FFmpeg override %q", path)
				}
				probes = append(probes, args)
				if len(probes) == 1 && tc.firstError != "" {
					return 0, errors.New(tc.firstError)
				}
				if tc.rejectNamed {
					return 0, errors.New("conversion failed")
				}
				return time.Second, nil
			}
			m.detectToneMapping(&hw)
			_, err := os.Stat(ffmpeg + ".runs")
			if (err == nil) != tc.wantList || len(probes) != 1 && len(probes) != 2 || (len(probes) == 2) != tc.wantRetry {
				t.Fatalf("device list: %v, probes: %q", err, probes)
			}
			if hw.ToneMapping != tc.ok || hw.Device != "" && (!tc.ok || !tc.wantRetry) {
				t.Fatalf("unexpected GPU: %+v", hw)
			}
			if !contains(probes[0], "-init_hw_device", "cuda=cu", "-init_hw_device", "vulkan=vk@cu") ||
				tc.system == "windows" && !contains(probes[0], "-loglevel", "verbose") {
				t.Fatalf("first probe %q", probes[0])
			}
			if tc.wantRetry {
				want := slices.Clone(probes[0])
				want[slices.Index(want, "verbose")] = "error"
				want[slices.Index(want, "vulkan=vk@cu")] = "vulkan=vk:" + model
				if !slices.Equal(probes[1], want) || tc.ok && hw.Device != model {
					t.Fatalf("second probe %q, device %q", probes[1], hw.Device)
				}
			}
		})
	}
}

func TestNVIDIAToneMappingUsesTheProvenDevice(t *testing.T) {
	t.Parallel()
	hw := Hardware{Method: "cuda", Encoders: []string{"h264_nvenc", "hevc_nvenc"}, Device: "NVIDIA GeForce RTX 4090", ToneMapping: true}
	m, f := measuringManager(t, chainTimes{sdrGPU: time.Second, sdrMemory: 2 * time.Second, hdrGPU: time.Second, hdrMemory: 2 * time.Second})
	timed, _ := m.measure(t.Context(), hw)
	if !timed.VulkanDecoding || timed.Device != hw.Device {
		t.Fatalf("timed GPU: %+v", timed)
	}
	check := func(name string, args []string) {
		t.Helper()
		if !contains(args, "-init_hw_device", "cuda=cu", "-init_hw_device", "vulkan=vk:"+hw.Device, "-filter_hw_device", "vk") {
			t.Errorf("%s lost the device: %q", name, args)
		}
	}
	for _, name := range []string{"check", "hdr gpu", "hdr memory"} {
		check(name, f.runs[name])
	}
	v := VideoEncoding{ToneMap: true, Hardware: &timed}
	check("Vulkan decode", v.inputs())
	v.Burn = new(2)
	check("burned subtitles", v.inputs())
	v.DecodeOnCPU = true
	check("processor decode", v.inputs())
	v.ToneMap = false
	if strings.Contains(strings.Join(v.inputs(), " "), "vulkan") || strings.Contains(strings.Join(f.runs["sdr gpu"], " "), "vulkan") {
		t.Error("SDR opened Vulkan")
	}
}
