# Windows 下构建 WeKnora Lite 后端（单文件 exe，SQLite + 内存队列）
# 依赖：Go 1.26+、MinGW gcc（CGO）、C:\Users\lenovo\tools\sqlite-include（sqlite3.h，sqlite-vec 编译需要）
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..')
Set-Location $root

$tools = 'C:\Users\lenovo\tools'
$env:Path = "$tools\go\bin;$tools\mingw64\bin;$env:Path"
$env:GOPROXY = 'https://goproxy.cn,direct'
$env:CGO_ENABLED = '1'
$env:CGO_CFLAGS = "-Wno-deprecated-declarations -I$tools\sqlite-include"

$v = (Get-Content VERSION).Trim()
$ld = "-w -s -X github.com/Tencent/WeKnora/internal/handler.Version=$v -X github.com/Tencent/WeKnora/internal/handler.Edition=lite -X google.golang.org/protobuf/reflect/protoregistry.conflictPolicy=warn"
go build -tags sqlite_fts5 -ldflags="$ld" -o WeKnora-lite.exe ./cmd/server
if ($LASTEXITCODE -ne 0) { throw "go build failed" }
Write-Host "Built $root\WeKnora-lite.exe"
