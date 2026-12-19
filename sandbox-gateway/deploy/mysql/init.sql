-- sandbox-gateway MySQL 初始化
-- 用法（root）：
--   mysql -uroot -p < deploy/mysql/init.sql
-- 本脚本只创建数据库并授予权限。使用空库启动网关，由网关一次性创建并核对表结构。

-- ---------------------------------------------------------------------------
-- 1) 库
-- ---------------------------------------------------------------------------
CREATE DATABASE IF NOT EXISTS `sandbox_gateway`
  DEFAULT CHARACTER SET utf8mb4
  DEFAULT COLLATE utf8mb4_unicode_ci;

-- ---------------------------------------------------------------------------
-- 2) 用户（请先改密码再执行）
-- ---------------------------------------------------------------------------
-- 生产请把 'CHANGE_ME_STRONG_PASSWORD' 换成强密码。
CREATE USER IF NOT EXISTS 'sandbox_gateway'@'%' IDENTIFIED BY 'CHANGE_ME_STRONG_PASSWORD';

GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, INDEX, REFERENCES
  ON `sandbox_gateway`.* TO 'sandbox_gateway'@'%';
