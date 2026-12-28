# 项目、仓库与工作区

[Projects](plugin.yaml) 管理仓库目录、项目以及项目中的工作区。所有构建配置都包含它。同一项目使用共享沙箱，任务可以沿用现有工作区，也可以从当前工作区复制独立快照。

[Register](plugin.go) 只接收上下文、Storage 的数据库访问接口和 Agent 的凭据接口。`Outputs` 提供项目服务和仓库目录。`projects.lock-space` 提供事务内的工作区锁，`projects.members` 通过 [ReadyMembers](workspaces/lock.go) 只返回已就绪的仓库，`projects.lookup` 供执行时解析仓库凭据。此时可以查询仓库，工作区执行还要等宿主接好沙箱。

[路由入口](routes/routes.go) 通过 `projects.repositories` 获得仓库服务。[仓库请求](repositories/httpapi/) 负责校验请求、查询占用并调用审计接口。

## 启动分两步

- [New](service.go) 先从 Storage 获取数据库，从 Agent 获取 Git 凭据解析函数。它创建[仓库目录](repositories/MODULE.md)，并在仓库变更时协调工作区对仓库的引用。
- 宿主创建[沙箱管理服务](../sandbox/README.md)后，调用 `Service.Open` 传入 `AcquireProject`。此时[工作区服务](workspaces/MODULE.md)才具备检出和准备工作目录的能力。会话服务随后接入，用于检查工作区的使用情况。

## 修改与排查

- 工作区由用户在页面创建。助手只能在当前目录中创建侧聊。
- 独立副本的创建与恢复从 [snapshot.go](workspaces/snapshot.go) 开始排查。检查原始检出来源和目标工作区的快照状态。
- 需要查看用户界面上的文件差异时，转到[工作区改动插件](../workspace-changes/README.md)。

## 仓库页面与项目树

[浏览器入口](web/plugin.ts) 将 `/settings/repositories` 登记到设置菜单。[仓库页](web/views/RepositoriesView.vue) 和[项目树](web/contracts/ProjectTree.vue)使用[项目客户端](web/api/projectsClient.ts)。跨插件引用项目树、工作区状态和项目操作时使用 [web/contracts](web/contracts/)。修改仓库凭据选择器时查看 [Agent 提供的组件](../agent/web/contracts/RepoCredentialSelect.vue)。

[仓库契约](openapi/paths/repositories.yaml) 负责目录读写，[项目契约](openapi/paths/projects.yaml) 覆盖项目和工作区操作。[浏览器词典](locales/) 包含 `projects`、`pages.repositories`、菜单和错误文案。服务端检出提示与对外错误分别在 [messages](messages/) 和 [errors.yaml](errors.yaml)。

## 边界与评审

[项目归属](workspaces/internal/store/access.go)由 Projects 维护。列表和单项操作以当前操作者为准，项目创建请求按所有者去重。更改图标、初始化脚本和仓库选择以及预留删除时，数据库写入同时核对项目、原所有者与版本。

[Resolve](workspaces/projects.go) 从项目记录返回沙箱所属账户 `Location.ProjectOwner`，这一内部字段不进入 JSON。会话创建和恢复时，[LockSession](workspaces/lifecycle.go) 在事务内用原操作者重新查询项目，并核对所有者、工作区和仓库选择。排查重试或权限变更时运行 [归属测试](workspaces/access_test.go)。

同一项目可有多个工作区，同一工作区可有多个会话。目录就绪、隔离副本和删除由 Projects 管理。改动快照交给 Workspace Changes，消息保留交给 Conversation。验证工作区删除后历史仍可按原归属读取，旧会话不能重新修改目录。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证独立快照如何复制多仓库中的暂存、未暂存和已删除文件。

```bash
go test ./plugins/projects/workspaces -run '^TestIsolatedSnapshot$' -count=1
(cd web && npm test -- ../plugins/projects/web/lib/projects/repositoryForm.test.ts ../plugins/projects/web/components/projects/workspaces.test.ts)
```

## 项目主页

左侧「项目」打开当前项目。用 `/project?project=<id>&tab=<id>` 定位项目页签。不可见的项目不会回退到另一个项目执行操作。仓库和工作区使用同一份项目列表，点击工作区即可查看详情。点击项目图标编辑图标，搜索会话的入口在任务树上方。

插件可从 `@plugins/projects/web/contracts/projectTabs` 导入 `defineProjectTab`，向 Web 插件的 `widgets` 贡献稳定的插件限定 ID、`order`、`icon`、`titleKey`、懒加载的 `component` 和可选的 `visible`。组件接收 `projectId`，卸载时应取消请求与订阅。可见条件只负责显示，服务端应重新鉴权。停用插件或失效的页签链接将返回概览。只有构建清单包含 Preview 时，所有者才看得到预览页签。沙箱插件可在 `projects.wake` 提供唤醒按钮，成功后通过 `recheck` 事件请求重新核对删除条件。

## 成员与升级

项目所有者可按完整站内账号添加管理员、开发者和只读成员。管理员可管理低级别成员，成员可主动退出。提交时校验当前账号、所有者、目标账号和项目修订号。授权与审计一起提交。共享项目从项目主页的选择器进入，独立查询元数据，不进入发起任务的项目列表。共享身份不开放他人的私聊、初始化脚本、日志、凭据、Shell 或桌面。跨账号执行仍待单独评审。

已有完整 RC1 安装先停止全部控制节点并备份数据库与文件存储，再用新二进制执行 `grasp upgrade-projects`（使用现有数据库及租户配置）。显式升级只接受已登记的来源版本、原有表结构和安装标识，验证新增表后才更新契约。中断后可用同一版本重跑。完成后统一部署新版本。旧节点不能写入新结构。回退需停机还原升级前一致备份并核对期间的撤权记录。新安装无须单独执行升级。

## 补充仓库

项目概览的「添加仓库」从已登记仓库选择来源和分支，目录沿用仓库设置。提交会核对项目和默认工作区两个版本，先在同一事务登记目录与选择，再独立检出。原工作区和任务副本不会自动加入新仓库。只有默认工作区增加这一项。检出失败可在详情中单独修正分支并重试。网络错误时先刷新核对原选择。

点击工作区打开检查面板，可按仓库编辑初始化脚本。脚本在新工作树创建时执行，清空保存可停用。不要把令牌写入脚本或日志。

### 归档、恢复与删除

在项目设置核对影响清单。确认绑定当前账号、操作、项目 ID、版本和资源摘要，五分钟后失效。结束活动会话、初始化、终端和桌面控制后再归档。保存并检查恢复点后才释放运行资源，已归档项目保留成员和会话历史。在项目切换器的「已归档项目」中恢复，使用项目时才唤醒。没有可验证恢复点时保留原数据，不能用空目录覆盖。

永久删除仅对所有者开放。需要完整匹配项目名。团队项目或存在其他账号会话时禁止删除。请提前单独备份。检查本地分支使用最近一次获取的远端跟踪引用，不能证明远端当前状态。带仓库但从未分配沙箱的项目可直接核对并确认删除。已有沙箱且处于停止状态时，在确认区点击「唤醒沙箱」重新检查。唤醒会消耗计算资源，完成后仍需输入项目名。未跟踪或未推送的工作会阻断删除。删除范围包括该项目的本地文件、工作区、会话、服务、预览和恢复点。全局仓库配置、远端 Git、审计和用量记录保留。

若连接中断，先刷新「已归档项目」，根据操作编号核对状态。未完成的操作继续阻止常规写入。同一操作可在租约释放后继续。不要手工删掉操作记录。恢复整套数据库备份前先核对备份之后的撤权及删除记录。
