# Orvix 项目问题库

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 复测通过后仍提示验收失败，项目有图片就无法自动续做 | 用 TestCodexVerificationBroaderRetry 验证 gofmt 后接 Go 复测、精确筛选被分组筛选覆盖，无关测试不能清除失败。用 TestCompletionCheckRound 的 asset、changedAsset、external 核对未变二进制资源不阻塞，资源变化或外部编辑仍停止。 |
| API 项目工具误拒绝普通文本、覆盖校验失败或权限丢失 | 用 TestRelayProjectPermissions 确认审核和读取保留首尾空白与 CRLF，旧内容不匹配时拒写，自动模式命令需审批。用 TestRelayProjectCompletion 检查三种协议的落盘和验收续做，desk.browser.test.cjs 的 apiPermission 检查窄屏选权、焦点与重开菜单。 |
| 主 Agent 长时间无进展、自动派发的子线程不可见 | 主线程只按自身可见事件计时。Codex 按实例和父线程从 thread_spawn_edges 查直接子线程，不能用 open 判断仍在执行。Claude Code 通过 Agent/Task 的工具编号关联子消息和后台通知。用 TestCodexChildren、TestClaudeChildren 和 desk.browser.test.cjs 的 codexChild、codexChildSmall、claudeChild、claudeChildSmall 检查状态、消息、切回和恢复。窄屏收起分栏时 visibility 过渡会阻止输入框聚焦，用 childrenSmall 验证。 |
| 双击选词后侧聊按钮闪退、引用丢失 | 在真实浏览器双击正文，确认原生弹层在 click 后保留。用 desk.browser.test.cjs 的 sideChat、sideChatSmall 检查浮动按钮和右键入口、引用移除、草稿保留及失败恢复。 |
| 工作台卡死、鼠标保持手形且点击无效 | 查 CrashLogs 的 lifecycle 日志中 shell_health。window_timeout 表示原生消息未应答，page_timeout 表示窗口仍应答但页面回执超时。LastPage 是最后一次回执，不能当作卡住后的实时状态。用 TestShellHealth 验证超时、恢复、去重与日志字段。临时 WebView2 窗口中阻塞页面 10 秒，确认可见但未获前台焦点时仍记录超时和恢复，最小化时暂停。 |
| 点击模型后菜单偏到右侧、对话区移位 | 用 desk.browser.test.cjs 的 fullAccess 和 fullAccessMenu 验证输入卡片带 transform 时打开菜单，按钮位置不变、菜单贴近按钮，切换权限后 Esc 恢复焦点。用 splitPicker 和 splitPickerWide 检查分屏窗口按钮不被遮挡。用 modelTabs 和 modelTabsSmall 验证悬停不切模型、方向键进出强度菜单、选档联动与搜索。检查裁剪时只追溯到浏览器顶层弹窗，仍须核对菜单与侧栏的边界及遮挡。 |
| 协作者误带到下一轮、子代理切换时丢草稿 | 用「手选协作者」用例验证发送后立即清空选择、拒发恢复、旧回执保留新选择。用 desk.browser.test.cjs 的 children 和 childrenSmall 验证分屏内直接切换、独立草稿、窄屏覆盖时后台控件不可聚焦及关闭后恢复。用 childrenSingle 检查深色输入栏内的协作者，配合 childrenList 确认宽屏任务靠正文右上侧、不遮挡消息，分屏时标题只显示一次。 |
| 桌面端闪退、崩溃日志缺少错误首行 | 按进程号核对 `%LOCALAPPDATA%\Orvix\CrashLogs` 中的 `lifecycle-*.log` 和崩溃堆栈，区分手动重开与更新。对照关闭来源、`main_return` 和独立监控写入的 `main_exit`，空堆栈或退出码 0 都不能单独证明正常退出。用 Windows GUI 参数运行 `TestLifecycleExit`、`TestLifecycleRetention` 和 `TestCrashLog`，覆盖主进程强制终止、重开保留、后台 panic、致命错误首行、界面退出码及正常退出清理。仅用 Go 的 `SetCrashOutput` 可能漏掉 fatal error 首行。 |
| 服务名被端口挤掉、日志错误提示重复 | 用 500px 宽卡片同时展示双端口、运行指标和多条日志错误，确认名称与启停按钮完整，侧栏和服务行不重复显示错误数。日志区验证单处定位、多处循环跳转、筛选与恢复。 |
| Codex 引导被旧回复挤出视口、分段耗时联动展开 | 引导确认不代表回复结束。用 TestSteerQueuedFollow 核对失败保留原文、同一消息续写、新消息分段及重载。用 chatStream.browser.test.cjs 的 steer、steerOnlyBefore 检查引导前后正文各显示一次，运行和完成时各段独立折叠，纯正文段无空按钮。 |
| 对话长代码折叠时卡顿、流式追加后自动收起 | 用 `chatStream.browser.test.cjs` 的 `fold` 场景检查第 19 行不跳高、千行 JSON 只渲染前 18 行、追加不重建预览，展开后焦点和内容保持，收起释放全文节点。对比更新耗时并核对复制原文、历史消息展开和切换会话。 |
| 已禁用账号仍显示使用中、切换后仍提示旧账号额度受限 | 草稿绑定被禁用或移除时，唯一可用同类账号应自动接替，保留输入和焦点，不自动发送。多候选或检测中不代选。打开绑定禁用账号的旧对话，确认侧栏仅标已禁用。预览其他账号不切换。验证禁用和限额提示处的切换、快照刷新、撤销和拒发恢复，核对发送请求的 Profile 与 AllowSwitch。旧回复不能改标新账号，额度刷新应跟随目标。进行中会话应另开草稿并保留原绑定。 |
| 取消收藏后新对话仍选旧默认模型 | 让原模型仍在账号目录中，取消收藏首项，检查跨助手的新对话和旧配置重载都选剩余收藏首项，已有草稿不变。另测空收藏和账号页单独设置的默认值。 |
| 助手交接缺图或中断续聊重复附图 | 中断后重载，只发「继续」或移除新图再发，检查不读取旧图，发送请求仅含当前草稿附件。 用真实图片和同轮引导中断后切换助手，检查完整和增量请求中的图片内容。重载纯图片消息后再交接，核对已读图片不重发、历史图片不重复写入新消息、缺图仍能发文字。 |
| 附件读取被拒、切会话丢附件或引用泄露 | Codex 和 Antigravity 在只读、审核、自动模式分别检查附件工具实际返回内容，确认无越权。四份日志重复到 80 项对照轮末上下文，批量搜索不能带入历史。关闭外部 PDF 工具，检查中文字体、扫描页及混合页，视频按秒验证实际取帧。上传中切会话再返回，离线重试并编辑重发，核对草稿归属和错误清除。同长度损坏后重传核对正文。跨项目引用只发送来源和消息范围，检查预览和工具返回的正文遮盖凭据，预览用 Tab、Esc 检查焦点。用 TestAttachmentThreadReference 验证重载后按消息读取原图与文件，禁止越界、嵌套读取和带入后续消息。 |
| Windows 后台进程、闪黑窗 | 检查直接启动和脚本派生的子进程。在桌面端启动、停止、重启服务，确认全程无控制台闪现。 |
| 服务就绪、端口可用但首页白屏 | 冷启动后从工作台打开实际地址，确认关键资源加载、首页内容可见且可交互。端口连通只证明有进程监听。 |
| 内置浏览器提示当前对话已切换、标签页一直初始化 | 用 desk.browser.test.cjs 的 browserChats、browserChatsSmall 核对聚焦回执后只重试一次，切走后旧操作失效。用 TestBrowserControllerTimeout 核对控制器超时重建、迟到回调、删除和再次打开。 |
| 内置浏览器快照重复整页、遗漏操作反馈或输出密码值 | 用 `node --test browser_snapshot.test.cjs` 核对表格行与按钮对应、弹窗隔离、增量恢复、截断后反馈、局部读取和密码框脱敏。用 TestBrowserMCPSnapshotOptions 和 TestBrowserSemanticOptions 检查参数传递。用同一 Edge 用例核对同名按钮、行定位、重绘恢复、长页滚动和字符预算，用 TestBrowserBatch 验证整批预检、标签隔离、并发拒绝和失败停步。比较 Token 时区分默认、增量和已知选择器三种条件。 |
| 内置浏览器打印后越界、遮挡对话 | 用 TestBrowserPrintLayout 检查过期尺寸、打印后宿主归属和收起状态，用 browserLayout、browserLayoutSmall 核对面板平移、高 DPI 和页面恢复。实机打印和取消后检查网页仍在面板内。 |
| 浏览器、默认外部打开失效 | 修改默认打开方式后分别立即打开、重启后再打开同一链接，核对实际打开位置。 |
| 项目排序、启动选中错误或多出空草稿 | 把空项目移到首位，选中其他项目的会话后冷启动，确认恢复原会话。无有效记录时按侧栏顺序选项目，空项目多次刷新不创建草稿，手动新建仍可用。 |
| AI 会话、恢复后仍显示失败 | 让失败会话续聊成功，切走再切回并重启，核对列表和详情的当前状态，保留历史失败记录。 |
| 历史分页、测试请求次数多于预期 | 仅对 `/api/chat/history` 排队和计数，排除并发的项目提示词请求。验证退出查找后停止补页，读取失败后仅手动重试。 |
| 自动化任务、巡检续聊变审核或丢失模型设置 | 核对任务重载、首轮入队与打开工作树续聊时的模型、强度、Fast 和权限。切换到不支持 Fast 的模型时清空速度，普通工作树不继承巡检写入权限。 |
