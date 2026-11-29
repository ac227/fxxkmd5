# fxxkmd5

[![CI](https://github.com/ac227/fxxkmd5/actions/workflows/ci.yml/badge.svg)](https://github.com/ac227/fxxkmd5/actions/workflows/ci.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/ac227/fxxkmd5)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

在本地对 **MD5** 做穷举、掩码或字典搜索，尽量找回原文（ preimage）。适合 CTF、弱口令恢复、自己手头哈希的实验性碰撞。

> **说明**：仅对你有权分析的哈希使用本工具。默认行为不联网。

实际参与哈希的是：**`MD5(prefix + 候选 + suffix)`**。  
`-prefix` / `-suffix` 可模拟常见盐拼在明文前或后。

---

## 功能概览

| 能力 | 说明 |
|------|------|
| 多阶段暴力 | `-profile`：`common` / `quick` / `deep` / `string` 等 |
| 单阶段暴力 | `-profile single` + `-c` / `-min` / `-max` |
| 掩码 | `-mask`，如 `ab?d?d` |
| 字典 | `-w words.txt`（`-` 表示 stdin） |
| 断点续跑 | 默认写入 `fxxkmd5.state.json` + `fxxkmd5.log` |
| GPU（可选） | Apple Silicon + `-gpu`，Metal 与 CPU 抢同一搜索队列 |

---

## 环境要求与编译

- **Go** 1.24+
- 任意 **macOS / Linux / Windows** 均可编译 **CPU 版**
- **GPU**：仅 **macOS Apple Silicon（arm64）**，且须 **CGO**

```bash
git clone https://github.com/ac227/fxxkmd5.git
cd fxxkmd5

# CPU 版（任意平台）
make build
# 或: go build -o fxxkmd5 .

# Apple Silicon：Metal GPU
make build-gpu
# 或: CGO_ENABLED=1 go build -o fxxkmd5 .

# 一键编译 + GPU 自检（Digit-6 → 123456）
./build.sh
```

发布到 GitHub 后，把 README 里 `OWNER` 换成你的用户名。

`./build.sh` 会输出 `GPU 自检: 通过…`，或明确报错原因。

---

## 快速上手

```bash
# 默认：-profile common 多阶段暴力
./fxxkmd5 e10adc3949ba59abbe56e057f20f883e

# 已知是 6 位纯数字
./fxxkmd5 -profile single -c digit -min 6 -max 6 e10adc3949ba59abbe56e057f20f883e

# 仅大小写字母 + 数字，多阶段（1–6 → 7 位 → 8 位）
./fxxkmd5 -profile string <32位hex小写md5>

# 字典
./fxxkmd5 -w passwords.txt -q <md5>

# 掩码：ab + 两位数字 → ab12
./fxxkmd5 -mask 'ab?d?d' 749d7048edd2de31c2c7a88d4d196254
```

**输出**：默认 `hash:明文`；`-q` 只打明文。  
**命中追加**：`-o found.txt` 每行 `hash:明文`。

---

## 搜索模式优先级

若同时指定多种方式，生效顺序为：

1. **字典**（`-w` 非空）
2. **掩码**（`-mask` 非空）
3. **暴力**（`-profile` 或 `-profile single`）

`common` 为默认 `-profile`；未指定时不是旧的「只扫 1–4 位 lower+digit」。

---

## 暴力配置 `-profile`

查看内置阶段与搜索空间：

```bash
./fxxkmd5 -profile list
```

| profile | 用途 |
|---------|------|
| `single` | 不做多阶段；仅用 `-c`、`-min`、`-max` |
| `quick` | 偏短口令：数字 4–8、小写、小写+数字 |
| `common`（**默认**） | 数字、小写、混合、字母、大小写+数字、hex、大写+数字 |
| `string` | **仅** `a–z` `A–Z` `0–9`：长度 1–6 → 固定 7 位 → 固定 8 位 |
| `deep` | 更长、更大字符集（含 ASCII、字母数字+符号等），耗时长 |

某一阶段未命中会自动进入下一阶段；全部阶段跑完仍无结果则退出码 `1`。

**手动单阶段示例**（注意：`-resume` 是独立开关，不要写成 `-resume single`）：

```bash
./fxxkmd5 -profile single -c string -min 7 -max 7 <md5>
```

---

## 字符集 `-c`（仅 `-profile single` 时控制暴力）

**预设**（可逗号组合，如 `lower,digit`）：

| 名称 | 含义 |
|------|------|
| `digit` | `0-9` |
| `lower` / `upper` | 小写 / 大写 |
| `alpha` | 大小写字母 |
| `alnum` / `string` | 字母 + 数字（二者等价） |
| `hex` | `0-9a-f` |
| `punct` | 常见符号 |
| `ascii` | 可打印 ASCII（0x20–0x7e） |

**自定义**：`-c` 写成一整个字符串即字面字符集，例如 `-c '@#?_'`。

多字节 Unicode 字符可作为候选单元，但 **GPU 仅支持单字节字符集**。

---

## 掩码 `-mask`

在暴力之外单独使用掩码时，会忽略 `-profile` / `-c` / `-min` / `-max`。

| 占位 | 含义 |
|------|------|
| `?d` | 数字 |
| `?l` / `?u` | 小写 / 大写 |
| `?h` | 十六进制字符 |
| `?s` | 符号 |
| `?a` | 可见 ASCII |
| `??` | 字面量 `?` |

示例：`-mask 'Pass?d?d?d'`。

---

## 盐与前缀 `-prefix` / `-suffix`

```bash
# 真实计算 MD5("salt:" + 候选 + "")
./fxxkmd5 -prefix 'salt:' -profile single -c lower -max 4 <md5>
```

续跑时 **盐、profile、字符集、长度、目标哈希** 必须与上次一致。

---

## 断点续跑与日志

默认每次运行会写：

| 文件 | 内容 |
|------|------|
| `fxxkmd5.state.json` | 参数指纹、阶段、索引、字典行号、已命中列表 |
| `fxxkmd5.log` | 时间线日志（启动、阶段、检查点、命中、中断） |

```bash
# 首次
./fxxkmd5 -profile single -c string -min 7 -max 7 <md5>

# Ctrl+C 后
./fxxkmd5 -resume -profile single -c string -min 7 -max 7 <md5>

# 自定义路径（两次都要相同）
./fxxkmd5 -state job.json -log job.log …
./fxxkmd5 -resume -state job.json -log job.log …
```

- 约每 **100 万次** 或 **5 秒** 写一次检查点。  
- **Ctrl+C**：保存进度，退出码 **130**。  
- 参数与 state 不一致会拒绝 `-resume`（需删掉 state 或改回相同参数）。  
- **`-no-checkpoint`**：不写 state/log，无法 `-resume`。  
- 字典 **`-w -`**（stdin）不支持续跑。

`state` 内 `config_key` 由目标列表与模式等生成；改目标或 `-profile` 即视为新任务。

---

## GPU（Apple Silicon）

```bash
CGO_ENABLED=1 go build -o fxxkmd5 .

./fxxkmd5 -gpu -profile single -c string -min 7 -max 7 <md5>
```

- 启动时打印 **`GPU Apple … + CPU ×N`** 表示 Metal 可用。  
- 打印 **`GPU 不可用: …（仅 CPU）`** 时只会用 CPU，请根据报错重新编译或去掉 `-gpu`。  
- **GPU + CPU** 共用同一索引进度（抢任务），不是「各扫一半空间」。  
- `-gpu-batch` 默认 `524288`，可按机器调整。  

**GPU 限制**：

- 仅 **单字节字符集** 暴力（`digit` / `string` / `alnum` 等）；多字节自定义集、字典模式不走 GPU。  
- `len(prefix)+len(suffix)+max(密码长度) ≤ 55`（单块 MD5 限制）。

7 位 `string` 空间约 **62^7 ≈ 3.5×10^13**，即使有 GPU 仍可能需 **数小时～数天**；建议插电并用 `-resume`。

---

## 并发与性能

| 选项 | 作用 |
|------|------|
| `-t N` | CPU worker 数，默认 CPU 核数 |
| `-q` | 关闭进度条等多余 stderr（仍会打印 `-gpu` 状态行） |
| `-no-checkpoint` | 略减磁盘 IO，适合短时任务 |

极致静音示例：

```bash
./fxxkmd5 -q -no-checkpoint … >/dev/null 2>&1
```

---

## 退出码

| 码 | 含义 |
|----|------|
| `0` | 所有目标均已命中 |
| `1` | 至少一个未命中（或跑完所有阶段仍无结果） |
| `2` | 参数 / 运行错误 |
| `130` | 用户中断（Ctrl+C），进度已保存（未使用 `-no-checkpoint` 时） |

---

## 常用示例

```bash
# 多目标
./fxxkmd5 -hash aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa \
          -hash bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb

# 哈希文件（支持 # 注释；兼容 hash:note 行，只取 32 位 hex）
./fxxkmd5 -hash-file targets.txt -profile quick

# 命中写入文件
./fxxkmd5 -o cracked.txt -profile common <md5>

# GPU + 断点续跑
./fxxkmd5 -gpu -resume -profile single -c string -min 7 -max 7 <md5>
```

---

## 常见问题

**Q：`./fxxkmd5 -resume single -c …` 报错？**  
A：`-resume` 是布尔开关，没有参数。应写：`-resume -profile single -c …`。

**Q：提示「状态文件与当前参数不匹配」？**  
A：删掉 `fxxkmd5.state.json` 重跑，或用与上次完全相同的参数 `-resume`。

**Q：`build.sh` 曾显示 GPU 未通过但打出 123456？**  
A：旧脚本用退出码误判；新版本以 stderr 是否含 `GPU 不可用` 及命中结果为准。请 `git pull` 后再 `./build.sh`。

**Q：比 hashcat 慢？**  
A：本工具侧重本地集成、中文日志、续跑与 profile；极限性能请用 hashcat 等成熟 GPU 框架。

---

## 许可证

[MIT](LICENSE)

---

## 帮助

```bash
./fxxkmd5 -h
```

与本文档不一致时，以当前二进制 `-h` 为准。
