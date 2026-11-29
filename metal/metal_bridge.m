#import <Metal/Metal.h>
#import <Foundation/Foundation.h>
#include "metal_bridge.h"
#include <string.h>

static id<MTLDevice> g_device;
static id<MTLLibrary> g_library;
static id<MTLComputePipelineState> g_pipeline;
static NSString *g_deviceName;

int metal_init(const char *source, char *err, size_t errCap) {
    @autoreleasepool {
        if (g_pipeline != nil) return 1;
        g_device = MTLCreateSystemDefaultDevice();
        if (g_device == nil) {
            if (err && errCap) snprintf(err, errCap, "未找到 Metal GPU");
            return 0;
        }
        g_deviceName = [g_device.name copy];
        NSError *error = nil;
        NSString *src = source ? [NSString stringWithUTF8String:source] : @"";
        g_library = [g_device newLibraryWithSource:src options:nil error:&error];
        if (g_library == nil || error != nil) {
            if (err && errCap) {
                snprintf(err, errCap, "编译 Metal: %s", [[error localizedDescription] UTF8String]);
            }
            return 0;
        }
        id<MTLFunction> fn = [g_library newFunctionWithName:@"crack_md5"];
        if (fn == nil) {
            if (err && errCap) snprintf(err, errCap, "找不到内核 crack_md5");
            return 0;
        }
        g_pipeline = [g_device newComputePipelineStateWithFunction:fn error:&error];
        if (g_pipeline == nil || error != nil) {
            if (err && errCap) snprintf(err, errCap, "管线创建失败");
            return 0;
        }
        return 1;
    }
}

void metal_shutdown(void) {
    g_pipeline = nil;
    g_library = nil;
    g_device = nil;
    g_deviceName = nil;
}

int metal_gpu_md5_selftest(char *err, size_t errCap) {
    if (g_pipeline == nil) {
        if (err && errCap) snprintf(err, errCap, "Metal 未初始化");
        return 0;
    }
    @autoreleasepool {
        if (g_library == nil) {
            if (err && errCap) snprintf(err, errCap, "Metal 库未就绪");
            return 0;
        }
        NSError *error = nil;
        id<MTLFunction> fn = [g_library newFunctionWithName:@"test_md5_kernel"];
        if (fn == nil) {
            if (err && errCap) snprintf(err, errCap, "缺少 test_md5_kernel");
            return 0;
        }
        id<MTLComputePipelineState> pipe = [g_device newComputePipelineStateWithFunction:fn error:&error];
        if (pipe == nil) {
            if (err && errCap) {
                const char *msg = error ? [[error localizedDescription] UTF8String] : "无法创建 test_md5 管线";
                snprintf(err, errCap, "%s", msg);
            }
            return 0;
        }
        id<MTLBuffer> out = [g_device newBufferWithLength:16 options:MTLResourceStorageModeShared];
        memset([out contents], 0, 16);
        id<MTLCommandQueue> queue = [g_device newCommandQueue];
        id<MTLCommandBuffer> cmd = [queue commandBuffer];
        id<MTLComputeCommandEncoder> enc = [cmd computeCommandEncoder];
        [enc setComputePipelineState:pipe];
        [enc setBuffer:out offset:0 atIndex:0];
        NSUInteger w = pipe.threadExecutionWidth;
        if (w == 0) w = 32;
        [enc dispatchThreads:MTLSizeMake(1, 1, 1) threadsPerThreadgroup:MTLSizeMake(w, 1, 1)];
        [enc endEncoding];
        [cmd commit];
        [cmd waitUntilCompleted];
        if (cmd.error != nil) {
            if (err && errCap) {
                snprintf(err, errCap, "GPU 执行失败: %s", [[cmd.error localizedDescription] UTF8String]);
            }
            return 0;
        }
        unsigned char expect[16] = {
            0x90, 0x01, 0x50, 0x98, 0x3c, 0xd2, 0x4f, 0xb0,
            0xd6, 0x96, 0x3f, 0x7d, 0x28, 0xe1, 0x7f, 0x72,
        };
        unsigned char *got = (unsigned char *)[out contents];
        if (memcmp(got, expect, 16) == 0) return 1;
        if (err && errCap) {
            snprintf(err, errCap,
                     "GPU MD5 结果异常（abc 向量），got=%02x%02x%02x%02x... expect=90015098...",
                     got[0], got[1], got[2], got[3]);
        }
        return 0;
    }
}

const char *metal_device_name(void) {
    if (g_deviceName == nil) return "";
    return [g_deviceName UTF8String];
}

int metal_crack_batch(
    const unsigned char *prefix, uint32_t prefixLen,
    const unsigned char *suffix, uint32_t suffixLen,
    const unsigned char *charset, uint32_t charsetLen,
    const metal_segment_t *segments, uint32_t segCount,
    uint64_t batchStart, uint64_t count,
    const unsigned char *targets, uint32_t targetCount,
    uint64_t *foundIndex,
    char *err, size_t errCap)
{
    if (g_pipeline == nil || count == 0) return 0;
    if (prefixLen + suffixLen + 32 > 55) {
        if (err && errCap) snprintf(err, errCap, "prefix+suffix+密码过长，GPU 暂不支持");
        return -1;
    }
    @autoreleasepool {
        id<MTLCommandQueue> queue = [g_device newCommandQueue];
        id<MTLBuffer> bPrefix = prefixLen ? [g_device newBufferWithBytes:prefix length:prefixLen options:MTLResourceStorageModeShared]
                                          : [g_device newBufferWithLength:1 options:MTLResourceStorageModeShared];
        id<MTLBuffer> bSuffix = suffixLen ? [g_device newBufferWithBytes:suffix length:suffixLen options:MTLResourceStorageModeShared]
                                          : [g_device newBufferWithLength:1 options:MTLResourceStorageModeShared];
        id<MTLBuffer> bCharset = [g_device newBufferWithBytes:charset length:charsetLen options:MTLResourceStorageModeShared];
        id<MTLBuffer> bSeg = [g_device newBufferWithBytes:segments length:segCount * sizeof(metal_segment_t) options:MTLResourceStorageModeShared];
        id<MTLBuffer> bTargets = [g_device newBufferWithBytes:targets length:targetCount * 16 options:MTLResourceStorageModeShared];
        uint32_t segCountVal = segCount;
        uint32_t targetCountVal = targetCount;
        id<MTLBuffer> bSegCount = [g_device newBufferWithBytes:&segCountVal length:sizeof(uint32_t) options:MTLResourceStorageModeShared];
        id<MTLBuffer> bPrefixLen = [g_device newBufferWithBytes:&prefixLen length:sizeof(uint32_t) options:MTLResourceStorageModeShared];
        id<MTLBuffer> bSuffixLen = [g_device newBufferWithBytes:&suffixLen length:sizeof(uint32_t) options:MTLResourceStorageModeShared];
        id<MTLBuffer> bCharLen = [g_device newBufferWithBytes:&charsetLen length:sizeof(uint32_t) options:MTLResourceStorageModeShared];
        uint64_t batchStartVal = batchStart;
        id<MTLBuffer> bBatchStart = [g_device newBufferWithBytes:&batchStartVal length:sizeof(uint64_t) options:MTLResourceStorageModeShared];
        id<MTLBuffer> bTargetCount = [g_device newBufferWithBytes:&targetCountVal length:sizeof(uint32_t) options:MTLResourceStorageModeShared];
        uint32_t zero = 0;
        id<MTLBuffer> bFoundFlag = [g_device newBufferWithBytes:&zero length:sizeof(uint32_t) options:MTLResourceStorageModeShared];
        uint64_t foundIdx = 0;
        id<MTLBuffer> bFoundIndex = [g_device newBufferWithBytes:&foundIdx length:sizeof(uint64_t) options:MTLResourceStorageModeShared];

        NSUInteger w = g_pipeline.threadExecutionWidth;
        if (w == 0) w = 32;
        MTLSize group = MTLSizeMake(w, 1, 1);

        uint64_t offset = 0;
        while (offset < count) {
            uint64_t chunk = count - offset;
            if (chunk > (1u << 18)) chunk = (1u << 18);

            uint64_t chunkStart = batchStart + offset;
            [bBatchStart contents];
            memcpy([bBatchStart contents], &chunkStart, sizeof(uint64_t));
            uint32_t zero = 0;
            memcpy([bFoundFlag contents], &zero, sizeof(uint32_t));

            MTLSize grid = MTLSizeMake((NSUInteger)chunk, 1, 1);
            id<MTLCommandBuffer> cmd = [queue commandBuffer];
            id<MTLComputeCommandEncoder> enc = [cmd computeCommandEncoder];
            [enc setComputePipelineState:g_pipeline];
            [enc setBuffer:bPrefix offset:0 atIndex:0];
            [enc setBuffer:bSuffix offset:0 atIndex:1];
            [enc setBuffer:bCharset offset:0 atIndex:2];
            [enc setBuffer:bSeg offset:0 atIndex:3];
            [enc setBuffer:bSegCount offset:0 atIndex:4];
            [enc setBuffer:bPrefixLen offset:0 atIndex:5];
            [enc setBuffer:bSuffixLen offset:0 atIndex:6];
            [enc setBuffer:bCharLen offset:0 atIndex:7];
            [enc setBuffer:bBatchStart offset:0 atIndex:8];
            [enc setBuffer:bTargets offset:0 atIndex:9];
            [enc setBuffer:bTargetCount offset:0 atIndex:10];
            [enc setBuffer:bFoundFlag offset:0 atIndex:11];
            [enc setBuffer:bFoundIndex offset:0 atIndex:12];
            [enc dispatchThreads:grid threadsPerThreadgroup:group];
            [enc endEncoding];
            [cmd commit];
            [cmd waitUntilCompleted];

            uint32_t *flag = (uint32_t *)[bFoundFlag contents];
            if (flag && *flag != 0) {
                uint64_t *idxp = (uint64_t *)[bFoundIndex contents];
                if (foundIndex && idxp) *foundIndex = *idxp;
                return 1;
            }
            offset += chunk;
        }
        return 0;
    }
}