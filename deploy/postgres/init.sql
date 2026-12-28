-- The official postgres image runs this once, against a new data directory.
-- Read passwords from the environment so neither secret is an argument.
\set ON_ERROR_STOP on
\getenv server_password GRASP_PG_SERVER_PASSWORD
\getenv gateway_password GRASP_PG_GATEWAY_PASSWORD
CREATE ROLE grasp LOGIN PASSWORD :'server_password';
CREATE ROLE grasp_gateway LOGIN PASSWORD :'gateway_password';
CREATE DATABASE grasp OWNER grasp;
CREATE DATABASE grasp_gateway OWNER grasp_gateway;
REVOKE CONNECT ON DATABASE grasp FROM PUBLIC;
REVOKE CONNECT ON DATABASE grasp_gateway FROM PUBLIC;
GRANT CONNECT ON DATABASE grasp TO grasp;
GRANT CONNECT ON DATABASE grasp_gateway TO grasp_gateway;
