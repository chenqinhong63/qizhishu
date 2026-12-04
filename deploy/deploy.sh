#!/usr/bin/env bash
# 企知枢 一键部署脚本（Ubuntu 22.04 / Debian 12，需要 root 或 sudo）。
# 用法：
#   git clone https://github.com/chenqinhong63/qizhishu.git && cd qizhishu
#   bash deploy/deploy.sh            # 第一次会生成 .env 并提示你填写模型密钥后退出
#   nano .env                        # 填 SILICONFLOW_API_KEY
#   bash deploy/deploy.sh            # 再运行一次：构建镜像并启动
# 之后更新代码： git pull && bash deploy/deploy.sh
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$(pwd)"
SUDO=""
if [ "$(id -u)" -ne 0 ]; then SUDO="sudo"; fi

log() { printf '\n\033[1;32m==> %s\033[0m\n' "$*"; }
die() { printf '\n\033[1;31m错误：%s\033[0m\n' "$*" >&2; exit 1; }

# ---------------------------------------------------------------- 1. Docker
if ! command -v docker >/dev/null 2>&1; then
  log "安装 Docker（使用阿里云镜像源，国内服务器更稳定）"
  curl -fsSL https://get.docker.com | $SUDO bash -s -- --mirror Aliyun
  $SUDO systemctl enable --now docker
fi
docker compose version >/dev/null 2>&1 || die "需要 Docker Compose v2.24 及以上（docker compose version 失败）"
DOCKER="docker"
if ! docker info >/dev/null 2>&1; then DOCKER="$SUDO docker"; fi

# ---------------------------------------------------------------- 2. 内存检查与 swap
mem_mb=$(awk '/MemTotal/ {printf "%d", $2/1024}' /proc/meminfo)
swap_mb=$(awk '/SwapTotal/ {printf "%d", $2/1024}' /proc/meminfo)
if [ "$mem_mb" -lt 3500 ] && [ "$swap_mb" -lt 2000 ]; then
  log "内存只有 ${mem_mb}MB，增加 4GB swap 以免构建时被系统杀掉"
  if [ ! -f /swapfile ]; then
    $SUDO fallocate -l 4G /swapfile && $SUDO chmod 600 /swapfile && $SUDO mkswap /swapfile >/dev/null
  fi
  $SUDO swapon /swapfile 2>/dev/null || true
fi

# ---------------------------------------------------------------- 3. .env
rand_hex() { openssl rand -hex "$1"; }
set_env() { # set_env KEY VALUE：仅当 KEY 不存在或为空时写入
  local key="$1" val="$2"
  if grep -qE "^${key}=.+" .env; then return; fi
  if grep -qE "^${key}=" .env; then
    sed -i "s|^${key}=.*|${key}=${val}|" .env
  else
    printf '%s=%s\n' "$key" "$val" >> .env
  fi
}

if [ ! -f .env ]; then
  log "生成 .env（随机密码与密钥）"
  cp .env.example .env
  chmod 600 .env
  # 默认示例密码不能用于公网：替换为随机值
  sed -i "s|^DB_PASSWORD=.*|DB_PASSWORD=$(rand_hex 16)|" .env
  sed -i "s|^REDIS_PASSWORD=.*|REDIS_PASSWORD=$(rand_hex 16)|" .env
fi
set_env JWT_SECRET "$(rand_hex 32)"
set_env SYSTEM_AES_KEY "$(rand_hex 32)"
set_env GIN_MODE release

if ! grep -qE '^SILICONFLOW_API_KEY=.{8,}' .env; then
  grep -q '^SILICONFLOW_API_KEY=' .env || echo 'SILICONFLOW_API_KEY=' >> .env
  printf '\n\033[1;33m还差一步：请编辑 %s/.env，填入 SILICONFLOW_API_KEY=你的硅基流动密钥，然后重新运行本脚本。\033[0m\n' "$ROOT"
  printf '（密钥只留在服务器上，不会进入 Git。）\n'
  exit 0
fi

# ---------------------------------------------------------------- 4. 构建并启动
COMPOSE="$DOCKER compose -f docker-compose.yml -f deploy/docker-compose.prod.yml"
export VITE_FRONTEND_COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"

log "构建镜像（第一次需要 10~25 分钟：要编译 Go 后端和前端）"
$COMPOSE build frontend app docreader

log "启动服务"
PROFILE_ARGS=""
if grep -qE '^DOMAIN=.+' .env; then PROFILE_ARGS="--profile https"; fi
$COMPOSE $PROFILE_ARGS up -d frontend app docreader postgres redis $( [ -n "$PROFILE_ARGS" ] && echo caddy )

log "等待后端健康检查"
for i in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:${APP_PORT:-8080}/health" >/dev/null 2>&1; then
    ok=1; break
  fi
  sleep 5
done
[ "${ok:-0}" = "1" ] || { $COMPOSE logs --tail=60 app; die "后端 5 分钟内没有就绪，请查看上面的日志"; }

ip=$(curl -fsS --max-time 5 https://ifconfig.me 2>/dev/null || hostname -I | awk '{print $1}')
log "部署完成"
if grep -qE '^DOMAIN=.+' .env; then
  echo "访问：https://$(grep '^DOMAIN=' .env | cut -d= -f2)"
else
  echo "访问：http://${ip}   （首次打开先注册账号；没有域名时是 HTTP，建议尽快配置域名和 HTTPS）"
fi
