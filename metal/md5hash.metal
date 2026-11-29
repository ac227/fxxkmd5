#include <metal_stdlib>
using namespace metal;

struct Segment {
    ulong start;
    ulong count;
    uint length;
};

inline uint rotl(uint x, uint n) { return (x << n) | (x >> (32 - n)); }

inline uint F(uint x, uint y, uint z) { return (z ^ (x & (y ^ z))); }
inline uint G(uint x, uint y, uint z) { return (y ^ (z & (x ^ y))); }
inline uint H(uint x, uint y, uint z) { return (x ^ y ^ z); }
inline uint I(uint x, uint y, uint z) { return (y ^ (x | ~z)); }

inline void md5_rounds(thread const uint X[16], thread uint state[4]) {
    uint a = state[0], b = state[1], c = state[2], d = state[3];
#define R1(a,b,c,d,k,s,t) { a = a + F(b,c,d) + X[k] + t; a = rotl(a,s) + b; }
#define R2(a,b,c,d,k,s,t) { a = a + G(b,c,d) + X[k] + t; a = rotl(a,s) + b; }
#define R3(a,b,c,d,k,s,t) { a = a + H(b,c,d) + X[k] + t; a = rotl(a,s) + b; }
#define R4(a,b,c,d,k,s,t) { a = a + I(b,c,d) + X[k] + t; a = rotl(a,s) + b; }
    R1(a,b,c,d, 0, 7,0xd76aa478u); R1(d,a,b,c, 1,12,0xe8c7b756u);
    R1(c,d,a,b, 2,17,0x242070dbu); R1(b,c,d,a, 3,22,0xc1bdceeeu);
    R1(a,b,c,d, 4, 7,0xf57c0fafu); R1(d,a,b,c, 5,12,0x4787c62au);
    R1(c,d,a,b, 6,17,0xa8304613u); R1(b,c,d,a, 7,22,0xfd469501u);
    R1(a,b,c,d, 8, 7,0x698098d8u); R1(d,a,b,c, 9,12,0x8b44f7afu);
    R1(c,d,a,b,10,17,0xffff5bb1u); R1(b,c,d,a,11,22,0x895cd7beu);
    R1(a,b,c,d,12, 7,0x6b901122u); R1(d,a,b,c,13,12,0xfd987193u);
    R1(c,d,a,b,14,17,0xa679438eu); R1(b,c,d,a,15,22,0x49b40821u);
    R2(a,b,c,d, 1, 5,0xf61e2562u); R2(d,a,b,c, 6, 9,0xc040b340u);
    R2(c,d,a,b,11,14,0x265e5a51u); R2(b,c,d,a, 0,20,0xe9b6c7aau);
    R2(a,b,c,d, 5, 5,0xd62f105du); R2(d,a,b,c,10, 9,0x02441453u);
    R2(c,d,a,b,15,14,0xd8a1e681u); R2(b,c,d,a, 4,20,0xe7d3fbc8u);
    R2(a,b,c,d, 9, 5,0x21e1cde6u); R2(d,a,b,c,14, 9,0xc33707d6u);
    R2(c,d,a,b, 3,14,0xf4d50d87u); R2(b,c,d,a, 8,20,0x455a14edu);
    R2(a,b,c,d,13, 5,0xa9e3e905u); R2(d,a,b,c, 2, 9,0xfcefa3f8u);
    R2(c,d,a,b, 7,14,0x676f02d9u); R2(b,c,d,a,12,20,0x8d2a4c8au);
    R3(a,b,c,d, 5, 4,0xfffa3942u); R3(d,a,b,c, 8,11,0x8771f681u);
    R3(c,d,a,b,11,16,0x6d9d6122u); R3(b,c,d,a,14,23,0xfde5380cu);
    R3(a,b,c,d, 1, 4,0xa4beea44u); R3(d,a,b,c, 4,11,0x4bdecfa9u);
    R3(c,d,a,b, 7,16,0xf6bb4b60u); R3(b,c,d,a,10,23,0xbebfbc70u);
    R3(a,b,c,d,13, 4,0x289b7ec6u); R3(d,a,b,c, 0,11,0xeaa127fau);
    R3(c,d,a,b, 3,16,0xd4ef3085u); R3(b,c,d,a, 6,23,0x04881d05u);
    R3(a,b,c,d, 9, 4,0xd9d4d039u); R3(d,a,b,c,12,11,0xe6db99e5u);
    R3(c,d,a,b,15,16,0x1fa27cf8u); R3(b,c,d,a, 2,23,0xc4ac5665u);
    R4(a,b,c,d, 0, 6,0xf4292244u); R4(d,a,b,c, 7,10,0x432aff97u);
    R4(c,d,a,b,14,15,0xab9423a7u); R4(b,c,d,a, 5,21,0xfc93a039u);
    R4(a,b,c,d,12, 6,0x655b59c3u); R4(d,a,b,c, 3,10,0x8f0ccc92u);
    R4(c,d,a,b,10,15,0xffeff47du); R4(b,c,d,a, 1,21,0x85845dd1u);
    R4(a,b,c,d, 8, 6,0x6fa87e4fu); R4(d,a,b,c,15,10,0xfe2ce6e0u);
    R4(c,d,a,b, 6,15,0xa3014314u); R4(b,c,d,a,13,21,0x4e0811a1u);
    R4(a,b,c,d, 4, 6,0xf7537e82u); R4(d,a,b,c,11,10,0xbd3af235u);
    R4(c,d,a,b, 2,15,0x2ad7d2bbu); R4(b,c,d,a, 9,21,0xeb86d391u);
    state[0] += a; state[1] += b; state[2] += c; state[3] += d;
#undef R1
#undef R2
#undef R3
#undef R4
}

inline void md5_digest(thread const uchar *msg, uint len, thread uchar out[16]) {
    uint M[16];
    for (uint i = 0; i < 16; i++) M[i] = 0;
    for (uint i = 0; i < len && i < 55; i++) {
        M[i >> 2] |= uint(msg[i]) << ((i & 3u) * 8u);
    }
    if (len < 56) {
        M[len >> 2] |= 0x80u << ((len & 3u) * 8u);
        M[14] = len * 8u;
    }
    uint st[4] = {0x67452301u, 0xefcdab89u, 0x98badcfeu, 0x10325476u};
    md5_rounds(M, st);
    for (uint i = 0; i < 4; i++) {
        out[i * 4]     = uchar(st[i] & 0xffu);
        out[i * 4 + 1] = uchar((st[i] >> 8) & 0xffu);
        out[i * 4 + 2] = uchar((st[i] >> 16) & 0xffu);
        out[i * 4 + 3] = uchar((st[i] >> 24) & 0xffu);
    }
}

inline bool digest_eq(thread const uchar *a, constant uchar *b) {
    for (uint i = 0; i < 16; i++) if (a[i] != b[i]) return false;
    return true;
}

kernel void test_md5_kernel(device uchar *out [[buffer(0)]]) {
    uchar msg[3] = {'a', 'b', 'c'};
    uchar d[16];
    md5_digest(msg, 3, d);
    for (uint i = 0; i < 16; i++) {
        out[i] = d[i];
    }
}

kernel void crack_md5(
    constant uchar *prefix [[buffer(0)]],
    constant uchar *suffix [[buffer(1)]],
    constant uchar *charset [[buffer(2)]],
    constant Segment *segments [[buffer(3)]],
    constant uint &segCount [[buffer(4)]],
    constant uint &prefixLen [[buffer(5)]],
    constant uint &suffixLen [[buffer(6)]],
    constant uint &charLen [[buffer(7)]],
    constant ulong &batchStart [[buffer(8)]],
    constant uchar *targets [[buffer(9)]],
    constant uint &targetCount [[buffer(10)]],
    device atomic_uint *foundFlag [[buffer(11)]],
    device ulong *foundIndex [[buffer(12)]],
    uint gid [[thread_position_in_grid]])
{
    if (atomic_load_explicit(foundFlag, memory_order_relaxed) != 0u) return;
    ulong idx = batchStart + gid;
    uint length = 0;
    ulong offset = 0;
    for (uint s = 0; s < segCount; s++) {
        Segment seg = segments[s];
        if (idx < seg.start + seg.count) {
            length = seg.length;
            offset = idx - seg.start;
            break;
        }
    }
    if (length == 0) return;
    uchar body[32];
    ulong base = ulong(charLen);
    for (int i = int(length) - 1; i >= 0; i--) {
        body[i] = charset[offset % base];
        offset /= base;
    }
    uchar msg[64];
    uint n = 0;
    for (uint i = 0; i < prefixLen; i++) msg[n++] = prefix[i];
    for (uint i = 0; i < length; i++) msg[n++] = body[i];
    for (uint i = 0; i < suffixLen; i++) msg[n++] = suffix[i];
  if (n > 55) return;
    uchar digest[16];
    md5_digest(msg, n, digest);
    for (uint t = 0; t < targetCount; t++) {
        if (digest_eq(digest, targets + t * 16)) {
            atomic_store_explicit(foundFlag, 1u, memory_order_relaxed);
            *foundIndex = idx;
            return;
        }
    }
}