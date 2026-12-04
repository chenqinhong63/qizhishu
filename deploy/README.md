# 企知枢 部署到腾讯云（Docker）

## 服务器要求

| 项 | 建议 |
| --- | --- |
| 规格 | 2 核 4G 起（轻量应用服务器或 CVM 均可）；内存不足 4G 时脚本会自动加 4G swap |
| 系统 | Ubuntu 22.04 / Debian 12 |
| 磁盘 | 50G 以上 |
| 安全组/防火墙 | 只放行 22（SSH）、80、443。**不要**放行 5432、6379、8080、50051 |
| 网络 | 能访问 GitHub 和硅基流动（`api.siliconflow.cn`）。国内服务器克隆 GitHub 慢时可先用镜像或手动上传代码 |

## 第一次部署

```bash
# 在服务器上
git clone https://github.com/chenqinhong63/qizhishu.git
cd qizhishu
bash deploy/deploy.sh       # 生成 .env（随机数据库密码、JWT、加密密钥），然后提示你填模型密钥
nano .env                   # 填 SILICONFLOW_API_KEY=...
bash deploy/deploy.sh       # 构建镜像并启动，约 10~25 分钟
```

完成后访问 `http://服务器公网IP`，先注册一个账号。**第一个注册的账号就是管理员，请自己先注册。**

## 配置 HTTPS（有域名时）

1. 域名解析到服务器公网 IP（国内服务器需要先备案）。
2. 在 `.env` 里加：
   ```
   DOMAIN=你的域名
   FRONTEND_BIND=127.0.0.1
   FRONTEND_PORT=8081
   ```
3. 重新运行 `bash deploy/deploy.sh`。Caddy 会自动申请和续期证书。

## 更新

```bash
git pull
bash deploy/deploy.sh
```

数据（数据库、上传文件）在 Docker 卷里，更新不会丢。

## 备份与排错

```bash
docker compose -f docker-compose.yml -f deploy/docker-compose.prod.yml ps
docker compose -f docker-compose.yml -f deploy/docker-compose.prod.yml logs -f app
# 备份数据库
docker exec WeKnora-postgres pg_dump -U postgres WeKnora > backup.sql
```

## 安全提醒

- `.env` 只存在服务器上（权限 600），不要提交到 Git，也不要发给任何人。
- 公网只暴露 80/443；数据库、Redis、后端端口都不对外。
- 没有 HTTPS 时登录密码是明文传输，请尽快配置域名。
