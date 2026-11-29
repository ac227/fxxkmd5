#!/bin/sh
set -e
cd "$(dirname "$0")"
export CGO_ENABLED=1
go build -o fxxkmd5 .
echo "已构建 $(uname -m) CGO=$CGO_ENABLED"
if ! err=$(./fxxkmd5 -gpu -no-checkpoint -profile single -c digit -min 6 -max 6 -q e10adc3949ba59abbe56e057f20f883e 2>&1); then
  :
fi
if echo "$err" | grep -q 'GPU 不可用'; then
  echo "GPU 自检: 失败"
  echo "$err" | head -3
  exit 1
fi
plain=$(echo "$err" | tail -1)
if echo "$plain" | grep -q 123456; then
  echo "GPU 自检: 通过（MD5+GPU 管线可用，命中 123456）"
else
  echo "GPU 自检: 失败"
  echo "$err"
  exit 1
fi