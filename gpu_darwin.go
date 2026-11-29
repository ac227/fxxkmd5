//go:build darwin && arm64 && cgo

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -I${SRCDIR}/metal
#cgo LDFLAGS: -framework Metal -framework Foundation
#include <stdlib.h>
#include "metal_bridge.h"
#include "metal_bridge.m"
*/
import "C"
import (
	_ "embed"
	"fmt"
	"sync"
	"unsafe"
)

//go:embed metal/md5hash.metal
var metalShaderSource string

var (
	gpuMu            sync.Mutex
	gpuReady         bool
	gpuInitErr       string
	gpuDeviceLabel   string
)

func initGPU() (bool, string) {
	gpuMu.Lock()
	defer gpuMu.Unlock()
	if gpuReady {
		return true, gpuDeviceLabel
	}
	if gpuInitErr != "" {
		return false, gpuInitErr
	}
	{
		errbuf := make([]byte, 512)
		csrc := C.CString(metalShaderSource)
		defer C.free(unsafe.Pointer(csrc))
		if C.metal_init(csrc, (*C.char)(unsafe.Pointer(&errbuf[0])), C.size_t(len(errbuf))) == 0 {
			gpuInitErr = C.GoString((*C.char)(unsafe.Pointer(&errbuf[0])))
			return false, gpuInitErr
		}
		if C.metal_gpu_md5_selftest((*C.char)(unsafe.Pointer(&errbuf[0])), C.size_t(len(errbuf))) == 0 {
			detail := C.GoString((*C.char)(unsafe.Pointer(&errbuf[0])))
			if detail == "" {
				detail = "未知原因"
			}
			gpuInitErr = "GPU MD5 自检失败: " + detail
			C.metal_shutdown()
			return false, gpuInitErr
		}
		gpuReady = true
		gpuDeviceLabel = C.GoString(C.metal_device_name())
	}
	return true, gpuDeviceLabel
}

func gpuDeviceName() string { return gpuDeviceLabel }

type gpuArgs struct {
	prefix, suffix  []byte
	charset         []byte
	segments        []C.metal_segment_t
	targets         []byte
}

func buildGPUArgs(cfg Config, plan []segment, flat []byte, targets *targetSet) gpuArgs {
	segs := make([]C.metal_segment_t, len(plan))
	for i, p := range plan {
		segs[i] = C.metal_segment_t{
			start:  C.ulonglong(p.start),
			count:  C.ulonglong(p.count),
			length: C.uint(p.length),
		}
	}
	tgts := make([]byte, 0, len(targets.bySum)*16)
	for _, hex := range targets.bySum {
		sum, _, err := parseMD5(hex)
		if err != nil {
			continue
		}
		tgts = append(tgts, sum[:]...)
	}
	return gpuArgs{
		prefix:   []byte(cfg.Prefix),
		suffix:   []byte(cfg.Suffix),
		charset:  append([]byte(nil), flat...),
		segments: segs,
		targets:  tgts,
	}
}

func gpuScanBatch(args gpuArgs, batchStart, count uint64) (hit bool, foundIdx uint64, err error) {
	if count == 0 {
		return false, 0, nil
	}
	errbuf := make([]byte, 256)
	var idx C.ulonglong
	rc := C.metal_crack_batch(
		bytesPtr(args.prefix), C.uint(len(args.prefix)),
		bytesPtr(args.suffix), C.uint(len(args.suffix)),
		bytesPtr(args.charset), C.uint(len(args.charset)),
		&args.segments[0], C.uint(len(args.segments)),
		C.ulonglong(batchStart), C.ulonglong(count),
		bytesPtr(args.targets), C.uint(len(args.targets)/16),
		&idx,
		(*C.char)(unsafe.Pointer(&errbuf[0])), C.size_t(len(errbuf)),
	)
	if rc < 0 {
		return false, 0, fmt.Errorf("%s", C.GoString((*C.char)(unsafe.Pointer(&errbuf[0]))))
	}
	if rc == 1 {
		return true, uint64(idx), nil
	}
	return false, 0, nil
}

func bytesPtr(b []byte) *C.uchar {
	if len(b) == 0 {
		return nil
	}
	return (*C.uchar)(unsafe.Pointer(&b[0]))
}

func gpuSupported(cfg Config, single bool) bool {
	if !cfg.GPU || !single {
		return false
	}
	if len(cfg.Prefix)+len(cfg.Suffix)+cfg.Max > 55 {
		return false
	}
	return true
}