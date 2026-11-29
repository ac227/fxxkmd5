//go:build !darwin || !arm64 || !cgo

package main

func initGPU() (bool, string) {
	return false, "GPU 仅支持 macOS Apple Silicon（需 CGO 编译）"
}

func gpuDeviceName() string { return "" }

type gpuArgs struct{}

func buildGPUArgs(Config, []segment, []byte, *targetSet) gpuArgs { return gpuArgs{} }

func gpuScanBatch(gpuArgs, uint64, uint64) (bool, uint64, error) {
	return false, 0, nil
}

func gpuSupported(Config, bool) bool { return false }