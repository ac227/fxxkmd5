#pragma once
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    uint64_t start;
    uint64_t count;
    uint32_t length;
} metal_segment_t;

/* Returns 1 if Metal is usable, 0 otherwise. err may be NULL. */
int metal_init(const char *source, char *err, size_t errCap);

void metal_shutdown(void);

/*
 * Scan global indices [batchStart, batchStart+count).
 * Returns 1 on hit (foundIndex set), 0 no hit in batch, -1 on error.
 */
int metal_crack_batch(
    const unsigned char *prefix, uint32_t prefixLen,
    const unsigned char *suffix, uint32_t suffixLen,
    const unsigned char *charset, uint32_t charsetLen,
    const metal_segment_t *segments, uint32_t segCount,
    uint64_t batchStart, uint64_t count,
    const unsigned char *targets, uint32_t targetCount,
    uint64_t *foundIndex,
    char *err, size_t errCap);

const char *metal_device_name(void);

int metal_gpu_md5_selftest(char *err, size_t errCap);

#ifdef __cplusplus
}
#endif