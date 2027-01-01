# Orvix 项目问题库

## 项目与会话

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 项目栏筛选菜单被短列表裁剪、关闭搜索丢焦点 | 用 chatStream.browser.test.cjs 的 historySearch 检查默认单行、135px 高列表底部排序可点击、菜单聚焦选中项、方向键不误选、关键词筛选失焦与 Esc 回焦、标题栏仅显示项目下拉与归档入口、一次点击打开归档并从原位返回后保留正文。项目下方仅展示独立对话，已移除项目的会话从全局搜索打开时须清除侧栏筛选、保持只读并显示重新关联入口。
| 项目排序、启动选中错误或多出空草稿 | 把空项目移到首位，选中其他项目的会话后冷启动，确认恢复原会话。无有效记录时按侧栏顺序选项目，空项目多次刷新不创建草稿，手动新建仍可用。 |
| AI 会话、恢复后仍显示失败 | 让失败会话续聊成功，切走再切回并重启，核对列表和详情的当前状态，保留历史失败记录。 |
| 历史分页、测试请求次数多于预期 | 仅对 `/api/chat/history` 排队和计数，排除并发的项目提示词请求。验证退出查找后停止补页，读取失败后仅手动重试。 |
| 旧 API 会话误续发或切换账号 | 用 TestInPlaceSwitchSafetyGuardrails 和工作台旧会话回归确认历史可读、禁止续发、不会把旧内容交给其他提供商。 |
| 上下文未归类差额过大或缺报后归零 | 用 TestContextParts 核对 Codex 原生指令去重、项目规则、工具定义及线程隔离，验证 ACP 工具参数、输出快照和进展消息只计一次。工作台核对上次上报标记及分项与差额之和等于上报总量。 |

## Git 面板

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 按行暂存成功但重复行位置错误、换行变化或覆盖其他暂存 | 用 TestGitLineBoundaries 在 diff.context=0 下双向核对重复行、CRLF、空文件和文件末尾换行。Git 可能偏移匹配，须对照原行号重放结果逐字节检查隔离索引。用 TestGitIndexPublishConflict 和 TestGitLinesLinkedWorktree 检查并发、取消、分离索引及主目录隔离。 |

## 账号与模型

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 已禁用账号仍显示使用中、切换后仍提示旧账号额度受限 | 草稿绑定被禁用或移除时，唯一可用同类账号应自动接替，保留输入和焦点，不自动发送。多候选或检测中不代选。打开绑定禁用账号的旧对话，确认侧栏仅标已禁用。预览其他账号不切换。验证禁用和限额提示处的切换、快照刷新、撤销和拒发恢复，核对发送请求的 Profile 与 AllowSwitch。旧回复不能改标新账号，额度刷新应跟随目标。进行中会话应另开草稿并保留原绑定。 |
| 收藏首次选推理强度跳到全部模型 | 区分手动切换账号和选模型触发的切换。用 desk.browser.test.cjs 的 favoriteEffort、profileFavorites 检查跨 Agent 首次选档、再次调档及跨账号选择后仍停留在收藏页。 |
| 取消收藏后新对话仍选旧默认模型 | 让原模型仍在账号目录中，取消收藏首项，检查跨助手的新对话和旧配置重载都选剩余收藏首项，已有草稿不变。另测空收藏和账号页单独设置的默认值。 |
| Codex 账号混入其他账号的模型或收藏 | 用两个账号分别配置独有模型和同名模型，验证切号、目录未加载、旧草稿、收藏和拖动默认值。账号管理页只展示本账号的探测结果。用 TestCodexFavoriteProfiles 核对旧收藏迁移、重载和写入失败恢复。 |
| 点击模型后菜单偏到右侧、对话区移位 | 用 desk.browser.test.cjs 的 fullAccess 和 fullAccessMenu 验证输入卡片带 transform 时打开菜单，按钮位置不变、菜单贴近按钮，切换权限后 Esc 恢复焦点。用 splitPicker 和 splitPickerWide 检查分屏窗口按钮不被遮挡。用 modelTabs 和 modelTabsSmall 验证悬停不切模型、方向键进出强度菜单、选档联动与搜索。检查裁剪时只追溯到浏览器顶层弹窗，仍须核对菜单与侧栏的边界及遮挡。 |

## 对话与侧聊

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 双击选词后侧聊按钮闪退、引用丢失 | 在真实浏览器双击正文，确认原生弹层在 click 后保留。用 desk.browser.test.cjs 的 sideChat、sideChatSmall 检查浮动按钮和右键入口、引用移除、草稿保留及失败恢复。首轮引用在上方，输入框始终归底且未遮挡回答。确认无快捷提问、历史选择和原文跳转入口，切换引用时问题、回答与草稿相互隔离，重选原引用能恢复草稿和回答。 |
| 断线后附件重复发送、漏收追加回执卡住输入框 | 用 `TestChatStreamReconnect` 压满慢订阅，重连后比对两路长正文和中断记录。用 `panel.test.cjs` 的断线迟到、漏收追加用例检查编辑中的新草稿及附件不被误删、旧附件不残留，轮次推进后解锁且不自动重发。 |
| 停止或断线时缺少最后几个字 | 用 `TestACPInterruptedTail` 验证定时刷新前断线、取消、达到上限时只补齐正文，排除执行器错误。用 `TestSingleChatStopPendingDelta` 核对停止后仅保留当前任务在途正文，旧任务不得写入新轮次。 |
| 中断重载后无法确认原生线程是否延续 | 用 `TestSingleChatResumeAfterStop` 检查三种助手的两轮完成、第三轮停止和第四轮续聊。界面快照只检查 Native，线程编号用重载后的会话和实际出队请求核对。未完成的用户输入仅作历史参考，中断残稿不进入新提示。分别设置 `ORVIX_TEST_CODEX=1` 和 `ORVIX_TEST_AGY_ACP=1` 运行 `TestLocalCodexStopResume` 和 `TestLocalACPStopResume`，用真实 CLI 连接本地模拟服务，核对每轮请求次数及残稿原文。 |
| 开启 Computer Use 后内置浏览器请求被取消 | Codex 的细粒度 MCP 审批也会影响内置工具。完全访问时仅对内置浏览器保持原有调用方式，桌面应用仍逐次确认。设置 `ORVIX_TEST_CUA=1` 运行 `TestLocalComputerUse`，用真实 Codex 和本地模拟响应在同一轮调用浏览器、分步定位并截取测试窗口、再调用浏览器，覆盖拒绝、停止、重载续聊和组件损坏。普通命令保持隐藏桌面隔离。 |
| 停止任务时仍发出排队的审批答复 | Go 的 select 在取消和答复同时就绪时可能选中答复。Codex 收到答复后再检查 ctx.Err()，用 `TestComputerUseStopWithPendingConsent` 验证已取消时不写回授权。 |
| Computer Use 授权选项冲突或跨轮复用 | 有 approval 字段时，分别检查 enum、const 和 oneOf 对 once 的限制，不能合并选项。用 `TestComputerUseConsent` 验证冲突时取消，用 `TestLocalComputerUse/accept` 验证同线程下一轮重新询问、旧编号失效和拒绝生效。 |
| Codex 认证失败回显原始错误 | 用 `TestTurnTerminalFrames` 和 `TestCodexTurnFailureDetail` 验证文本和结构化 401 均隐藏原文，仍能识别登录失效，普通配置错误保留变量名。 |
| 单对话中断丢正文、重复排队变引导、路径回填误执行 | 用 `TestSingleChat` 核对中断重载、进展与正文分段、队列转引导只解码一次。用 `panel.test.cjs` 检查重复 Ctrl+Enter、历史隔离与超时重试，用 `chatStream.browser.test.cjs` 的 singleChat、nativeCommands、timeout 检查窄窗按钮、失败回填和原生命令。 |
| Codex 引导被旧回复挤出视口、分段耗时联动展开 | 引导确认不代表回复结束。用 TestSteerQueuedFollow 核对失败保留原文、同一消息续写、新消息分段及重载。用 chatStream.browser.test.cjs 的 steer、steerOnlyBefore 检查引导前后正文各显示一次，运行和完成时各段独立折叠，纯正文段无空按钮。 |
| 对话长代码折叠时卡顿、流式追加后自动收起 | 用 `chatStream.browser.test.cjs` 的 `fold` 场景检查第 19 行不跳高、千行 JSON 只渲染前 18 行、追加不重建预览，展开后焦点和内容保持，收起释放全文节点。对比更新耗时并核对复制原文、历史消息展开和切换会话。 |

## 附件与引用

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 助手交接缺图或中断续聊重复附图 | 中断后重载，只发「继续」或移除新图再发，检查不读取旧图，发送请求仅含当前草稿附件。 用真实图片和同轮引导中断后切换助手，检查完整和增量请求中的图片内容。重载纯图片消息后再交接，核对已读图片不重发、历史图片不重复写入新消息、缺图仍能发文字。 |
| 附件读取被拒、切会话丢附件或引用泄露 | Codex 和 Antigravity 在只读、审核、自动模式分别检查附件工具实际返回内容，确认无越权。四份日志重复到 80 项对照轮末上下文，批量搜索不能带入历史。关闭外部 PDF 工具，检查中文字体、扫描页及混合页，视频按秒验证实际取帧。上传中切会话再返回，离线重试并编辑重发，核对草稿归属和错误清除。同长度损坏后重传核对正文。跨项目引用只发送来源和消息范围，检查预览和工具返回的正文遮盖凭据，预览用 Tab、Esc 检查焦点。用 TestAttachmentThreadReference 验证重载后按消息读取原图与文件，禁止越界、嵌套读取和带入后续消息。 |

## 多 Agent 协作与自动化任务

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 同一轮连续派单缺少早期任务卡，迟到的停止操作误停后续任务 | 用 `TestCodexPeerMCP` 核对首单失败、第二单成功后，进行中及重载后的汇总消息都按顺序保留两张卡片。用 `TestSubtaskLateStop` 核对只有仍在执行或等待的协作子线程才向主任务传递停止操作。 |
| 主 Agent 长时间无进展、自动派发的子线程不可见 | 主线程只按自身可见事件计时。Codex 按实例和父线程从 thread_spawn_edges 查直接子线程，不能用 open 判断仍在执行。Claude Code 通过 Agent/Task 的工具编号关联子消息和后台通知。用 TestCodexChildren、TestClaudeChildren 和 desk.browser.test.cjs 的 codexChild、codexChildSmall、claudeChild、claudeChildSmall 检查状态、消息、切回和恢复。窄屏收起分栏时 visibility 过渡会阻止输入框聚焦，用 childrenSmall 验证。 |
| 协作者误带到下一轮、子代理切换时丢草稿 | 用「点名协作者」用例验证发送后立即清空选择、拒发恢复、旧回执保留新选择。用 geminiHY、geminiPreview 检查模型缩写、歧义拦截与发送前固定目标，避免清空草稿后回退默认模型。TestGeminiPing、TestCrossPlatformPeer 和 TestSubtaskCollaborationSpawnAndPersist 覆盖单次测试、跨平台派发、父线程只留最终回复和卡片。用 peerCodex、peerCodexSmall 检查账号与模型点名、焦点和发送参数。模型显示名可能以其他 CLI 别名开头，匹配后跳过该段的二次派发。用 TestCodexPeer 检查子线程独立绑定、本轮权限与重载续聊。自然语言未命中前端时，检查主线程实际收到的 orvix_list_agents、orvix_delegate 及开发者指令，验证非默认模型执行回执和失败后释放名额。用 desk.browser.test.cjs 的 children 和 childrenSmall 验证分屏内直接切换、独立草稿、窄屏覆盖时后台控件不可聚焦及关闭后恢复。用 childrenSingle 检查深色输入栏内的协作者，配合 childrenList 确认宽屏任务靠正文右上侧、不遮挡消息，分屏时标题只显示一次。 |
| 自动化任务、巡检续聊变审核或丢失模型设置 | 核对任务重载、首轮入队与打开工作树续聊时的模型、强度、Fast 和权限。切换到不支持 Fast 的模型时清空速度，普通工作树不继承巡检写入权限。 |
| 复测通过后仍提示验收失败，项目有图片就无法自动续做 | 用 TestCompletionCheckRound 的 lateStop 和 lateStopSingleQuote 分别核对 PowerShell 双引号外层带分段引号、单引号外层带转义的命令。保留原始命令包装，确认增加 -v 后首次复测通过即停止续做。用 lateStopNested 回放双引号外层的子测试复测。用 TestCodexVerificationEmptyRetry 核对退出码为 0 但未运行用例时保留失败，实际通过后恢复，多包中部分空包不阻塞。用 TestCodexVerificationBroaderRetry 验证子测试路径分段引号、父测试覆盖子测试、省略当前包、增加 -v 和 -count=1、gofmt 后接 Go 复测、精确筛选被分组筛选覆盖。其他目录、包、兄弟用例或仅按子用例名筛选顶层测试不能清除失败。用 TestCompletionCheckRound 的 asset、changedAsset、external 核对未变二进制资源不阻塞，资源变化或外部编辑仍停止。 |
| 自动验收后耗时变短、原总结丢失或重复复测 | 用 TestCompletionCheckRound/fresh 核对原起点、分轮用量及重载后的累计耗时和正文，用 TestCompletionCheckInterrupted 核对中断，浏览器用 chatStream 的 completion 检查展开。用 TestCodexVerificationBroaderRetry 覆盖包名在 -run 前及 -v -count=1，用 TestCodexVerificationPackageSummary 核对后接 Git 检查时的原始首行摘要，不能以组合命令退出码认定测试通过。 |

## 内置浏览器与外部打开

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| 窄窗交互预览遮挡后台按钮，Tab 焦点落入后台 | 用 `desk.browser.test.cjs` 的 htmlDemo、htmlDemoSmall 检查打开、刷新、关闭及 820/821 像素切换。覆盖时侧栏、工作区、文件抽屉和状态栏均应禁用交互，预览标题可按 Tab 移到关闭按钮，Esc 后焦点回到原链接。 |
| 内置浏览器提示当前对话已切换、标签页一直初始化 | 用 desk.browser.test.cjs 的 browserChats、browserChatsSmall 核对正常及延迟 1.2 秒的聚焦回执收到后只重试一次。用 TestBrowserChatFocusOrder 核对跨通道乱序及后台请求不能抢焦点。用 panel.test.cjs 核对 WebMessage 或 SSE 丢失时由 HTTP 直接确认对话、同步超时、投递失败和切走后不重发，迟到回执不重复操作。用 TestBrowserControllerTimeout 和 TestBrowserControllerTimeoutSlowFirst 核对并行重试失败时首次创建仍有效、总超时释放标签、迟到回调、删除和再次打开。实机让同一标签发起两次控制器创建，核对只导航一次、关闭后能重开。 |
| 内置浏览器快照重复整页、遗漏操作反馈或输出密码值 | 用 `node --test browser_snapshot.test.cjs` 核对表格行与按钮对应、弹窗隔离、增量恢复、截断后反馈、局部读取和密码框脱敏。用 TestBrowserMCPSnapshotOptions 和 TestBrowserSemanticOptions 检查参数传递。用同一 Edge 用例核对同名按钮、行定位、重绘恢复、长页滚动和字符预算，用 TestBrowserBatch 验证整批预检、标签隔离、并发拒绝和失败停步。比较 Token 时区分默认、增量和已知选择器三种条件。 |
| 内置浏览器首次收起后网页残留 | 用 TestBrowserClosePaneDuringTabRelease 检查标签释放时原生窗口隐藏、迟到布局、对话隔离和再次开关。隐藏与收起须校验对话归属，但不能依赖活动标签仍可访问。 |
| 内置浏览器打印后越界、遮挡对话 | 用 TestBrowserPrintLayout 检查过期尺寸、打印后宿主归属和收起状态，用 browserLayout、browserLayoutSmall 核对面板平移、高 DPI 和页面恢复。实机打印和取消后检查网页仍在面板内。 |
| 浏览器、默认外部打开失效 | 修改默认打开方式后分别立即打开、重启后再打开同一链接，核对实际打开位置。 |

## 桌面端与崩溃诊断

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| Windows 原生异常只有退出码，缺少 DMP | 在 Windows amd64 用 GUI 参数运行 TestNativeDump 和 TestNativeDumpRetention，核对异常地址所在模块、故障线程上下文和栈、可恢复异常不生成文件、目录不可写时记录失败。Go 可能先于系统顶层筛选器退出，需在隔离的真实 WebView2 壳中触发原生故障验证转储和恢复。主进程与壳共用 CrashLogs 下最近 5 份 orvix-native-*.dmp，可能含敏感栈数据。强制终止 Job 不会经过异常处理器。 |
| 工作台进程 0xC0000005 后主进程跟着退出 | 用 TestWebViewCallbackInterfaces、TestWindowMessageIntegerParam、TestShellRestart 检查回调只接受自身接口与 IUnknown、原生引用释放、窗口整数参数、重启限次和关闭取消。隔离 WebView2 数据目录，反复导航和关闭标签，通过测试壳专属 Job 模拟异常退出，确认后台继续运行、窗口重新加载且正常关闭不重开。模拟退出不能证明复现了原始内存错误。 |
| WebView2 关闭时重入、迟到回调或退出后白屏 | 用 TestShellReleaseReentry、TestShellLateEnvironment、TestBrowserLateEnvironment 检查 Close 前撤下接口、关闭后拒绝旧回调和排队任务。用 TestShellWebViewFailureRecovery 验证短暂卡顿保留页面，渲染进程退出先延迟重载，重载失败、冷却期内再次退出或浏览器进程退出时限次重建。shell_webview_lost 对应退出码 72。page_timeout 的 StackFile 仅为宿主 Go 栈，不能推断页面脚本或原生异常位置。 |
| 切换配色后侧栏时间或状态难辨 | 用 desk.browser.test.cjs 的 sidebarColors 检查默认、暖陶、石墨在深浅模式下的普通行和选中行，确保标题、时间和状态文字对比度至少为 4.5∶1。新增主题时同步扩展用例。 |
| 设置去掉边框后选中项或代码注释难辨 | 用 desk.browser.test.cjs 的 settings、settingsSmall 检查三套配色的深浅模式。对照分段控件的实际滑块与轨道底色，按预览区底色核验代码高亮对比度至少为 4.5∶1，并检查窄窗换行。 |
| 侧栏收放或设置弹窗卡顿 | 用 desk.browser.test.cjs 的 motion、reducedMotion 检查首帧布局、弹窗效果和分类焦点。逐帧比较侧栏右边界，避免用外边距或宽度动画让整个工作区持续重排。检查弹窗首帧可见性，避免全屏模糊、淡入和内容缩放叠加。 |
| 升级后配色或其他偏好被重置 | 用 TestSettingsUnknownPalette 确认读到未知配色名时只回退配色，首次保存保留原文件备份。用 TestSettingsPaletteRestart 检查新进程恢复明暗、配色和布局。用工作台“设置配色保存失败”用例检查重试前后台布局保存不会带出未提交的预览。 |
| 工作台卡死、鼠标保持手形且点击无效 | 查 CrashLogs 的 lifecycle 日志中 shell_health。window_timeout 表示原生消息未应答，按 StackFile 查壳进程 Go 堆栈。page_timeout 表示窗口仍应答但页面回执超时。LastPage 是最后一次回执，不能当作卡住后的实时状态。用 TestShellHealth 验证超时、恢复、去重与日志字段。临时 WebView2 窗口中阻塞页面 10 秒，确认可见但未获前台焦点时仍记录超时和恢复，最小化时暂停。 |
| 点击对话外链后工作台冻结 | WebView2 新窗口会等待原生 UI 线程。桌面端在默认跳转前拦截 HTTP(S) 外链，走主进程 openExternal，避免浏览器继承壳的 Job。用 chatStream 的 external 场景验证失败重试与草稿焦点，用 TestShellDeferredActivationAndReload 确认 WM_ACTIVATE 内不调用 WebView2。 |
| 连续缩放工作台时出现卡顿 | WM_SIZE、WM_SHOWWINDOW 和 DPI 变化会嵌套。用 TestShellResizeBurst 确认同批消息合并后按最终客户区布局，隐藏时暂停、恢复时重排。最大化状态未变时避免重复执行脚本，页面主动同步时仍需回传。 |
| 桌面端闪退、崩溃日志缺少错误首行 | 按进程号核对 `%LOCALAPPDATA%\Orvix\CrashLogs` 中的 `lifecycle-*.log` 和崩溃堆栈，区分手动重开与更新。对照关闭来源、`main_return` 和独立监控写入的 `main_exit`，空堆栈或退出码 0 都不能单独证明正常退出。用 Windows GUI 参数运行 `TestLifecycleExit`、`TestLifecycleRetention` 和 `TestCrashLog`，覆盖主进程强制终止、重开保留、后台 panic、致命错误首行、界面退出码及正常退出清理。仅用 Go 的 `SetCrashOutput` 可能漏掉 fatal error 首行。 |

## 服务与进程

| 模块 / 症状 | 修改后怎么验证 |
| --- | --- |
| Vim 终端测试偶发等待 resized.txt 超时、未保存或未退出 | 用 `TestTerminalVim -count=50` 复测。VimEnter 后通过交互命令确认 90×25，再等输出连续静默 50 ms 才调整窗口。用 Ctrl-L 触发重绘，等 VimResized 报告 100×30 再编辑，核对 cmd 退出标记和落盘内容。排查竞态可并发运行 4 个独立用例，仅把文件轮询缩至 1 ms。初始尺寸落盘后立即调整窗口可能漏掉通知，事后重复重绘也无法保证恢复。 |
| 隐藏桌面内测试交互登录失败 | 用 `TestUsageDesktop` 比较调用方和交互子进程的实际桌面，默认受管 CLI 应另建隐藏桌面。宿主可能已在隐藏桌面运行。 |
| Antigravity 并行测试结束后临时数据库仍被占用 | 设置 `ORVIX_TEST_AGY_ACP=1`，用 `TestLocalACPParallel -count=5` 验证一路停止、另一路引导续写和临时目录清理。任务完成后进程可能仍等待复用，清理前按测试会话 ID 取回进程、取消并等待退出。 |
| 交互终端黑边、闪烁或抢焦点 | 用 desk.browser.test.cjs 的 shortTerminal 核对视口与面板同色，同项目快照刷新不重连、不打断输入和拖选，切换标签与手动重连仍可用。Vue 多源 watch 直接包含 shallowRef 时会强制触发回调。 |
| 服务名被端口挤掉、日志错误提示重复 | 用 500px 宽卡片同时展示双端口、运行指标和多条日志错误，确认名称与启停按钮完整，侧栏和服务行不重复显示错误数。日志区验证单处定位、多处循环跳转、筛选与恢复。 |
| Windows 后台进程、闪黑窗 | 检查直接启动和脚本派生的子进程。在桌面端启动、停止、重启服务，确认全程无控制台闪现。 |
| 服务就绪、端口可用但首页白屏 | 冷启动后从工作台打开实际地址，确认关键资源加载、首页内容可见且可交互。端口连通只证明有进程监听。 |

## 项目导航

按任务查找入口，只读相关实现和测试。前端路径相对于 `workbench/`，其余路径相对于仓库根目录。

| 功能 | 主要入口 |
| --- | --- |
| 启动、托盘、窗口、WebView2 | `main.go`、`ui_shell_windows.go` |
| 本地 HTTP 服务、工作台通信 | `dashboard.go`、`workbench.go` |
| 项目配置、进程管理 | `project.go`、`project_api.go`、`process.go` |
| AI 执行、会话状态、历史存储 | `agents.go`、`agent_history.go`、`history_db.go` |
| 工作树创建、自动收尾、应用与冲突 | `parallel_tree.go`、`parallel_auto.go`、`parallel_apply.go`、`parallel_conflict.go` |
| 工作台入口、模板与样式 | 前端 `panel.ts`、`panel.html`、`template.cjs`、`styles/` |
| 对话、服务、设置 | 前端 `chat.ts`、`services.ts`、`settings.ts` |
| 需求管理与项目偏好 | `workflow.go`、前端 `workflow.ts`、`workflow.html` |
| 局部回归、本地编译、全量验证 | `regression.cjs`、`local-update.ps1`、`build.ps1` |

## 界面与交互

- 界面紧凑，优先就地操作，去掉重复入口、常识性说明和无用装饰。精简时折叠次要详情，保留功能入口。重大改版需取舍时优先展示交互原型。
- 独立且高频的功能优先从侧边栏进入主工作区，与对话工作台、服务总览平级。弹窗适用于简短确认、临时输入和局部设置。切换页面时保留草稿和必要的操作状态。
- 常用操作直接展示，低频操作放在对应区域的右键菜单。避免用 `⋯` 展开设置或更多菜单。右键菜单只展示当前有意义的操作，不重复已有快捷键或明显按钮，不在空态堆叠禁用项。
- 调整交互时检查同类入口，优先复用完整实现，保持操作和反馈一致。能一步完成就不拆分。由程序处理技术细节，自动维护状态，能推导的配置自动填写，避免重复填写或确认。检查空态、加载、失败、重复点击、并发和恢复路径。
- 优先复用现有 Vue 组件、模板片段、浏览器原生能力和样式变量。兼顾深浅主题、窄窗口、高 DPI 和长文本，确保按钮可达、弹层不越界。

## 实现与资源管理

- 优先保证可维护性、功能完整和操作流畅，允许合理的资源开销。性能优化先测量并定位瓶颈，再对比优化前后的实测结果。后端优先复用 Go 标准库、Win32、COM、WebView2 和已有依赖。
- 校验目录、环境变量、任务归属和状态。用 Go `error` 返回错误，包装时保留原因。关键操作完成或失败时记录必要上下文，不输出凭证或环境变量值。避免重复日志，按查阅需要控制历史记录规模。
- 避免阻塞界面或重复启动。只通过 Job Object 终止本应用管理的进程树，不按名称或端口杀进程。区分隐藏、托盘和退出，避免高频轮询，窗口隐藏时暂停非必要采样和定时器。
- 组件卸载或窗口退出时，按资源归属清理监听、定时器、SSE 连接、WebView2、COM 对象和原生句柄。
- 使用仓库工具链 `.tools/go/bin/go.exe`，修改 Go 后用 `.tools/go/bin/gofmt.exe` 格式化相关文件。前端依赖位于 `workbench/`，由 TypeScript 检查、esbuild 打包，Go 通过 `go:embed` 嵌入资源。修改源码后重新构建，不直接编辑生成的 `workbench/assets/ui.js`、`ui.css`、`heic.js`。

## Git 与工作树

- Agent 可使用只读 Git 命令。分配独立工作树后，默认只在其中修改、验证并汇报。工作树由分配它的工具管理，Agent 不自行写入主目录、合并分支或移除工作树。其他 Git 写操作须经用户明确授权。提交使用 Conventional Commits 前缀和简短中文标题，空一行后用列表说明变更。
- 维护 Orvix 的工作树逻辑时，创建工作树须带入主目录未提交修改并记录初始快照。自动模式串行应用，手动模式等待确认。核对项目、工作树归属、目标分支和改动范围。
- 以初始快照为基准，对任务结果和主目录最新内容做三方预合并。生成包含增删改的完整补丁，在主目录执行 `git apply --check`，通过后用 `git apply` 应用同一补丁。禁止直接覆盖或部分应用。保留原有修改和暂存状态，新增改动保持未暂存。
- 冲突或预检失败时不写入主目录。应用后复核主目录与预合并结果一致、任务内容未变化且无其他待保留文件，才可清理本任务工作树和临时分支。验证或清理异常时停止，保留现场并报告进度与原因。不得强制删除或清理其他工作树。

## 验证与交付

- 日常对话只验证本轮影响范围。单一行为有明确用例时直接用 `node --test --test-name-pattern` 或 `.\.tools\go\bin\go.exe test -run`。跨模块或影响面不明确时在根目录执行 `npm test -- 本轮文件路径...`，只传本轮文件，未覆盖的行为另补测。新增跨文件回归组可登记在 `regression.cjs`。
- 同一轮代码和环境未变时，复用已通过的测试和浏览器走查结果，只补缺失场景。近期改动的跨任务排查、额外探索交给智能巡检，当前需求的核心操作、异常恢复和数据安全仍在本轮验证。
- 修复前核对环境、配置和状态，排查同类路径。能复现就先写失败用例，修后复测并保留。按原需求走通用户操作，涉及持久化时验证重启后状态。启停测试用临时项目，确认服务可用、停止后端口释放。
- 界面改动编译前用本地预览页在真实浏览器中实际操作，检查焦点、遮挡及状态恢复。优先用 DOM、尺寸、位置和状态检测辅助判断。普通调整截取关键区域做一次视觉验收。复杂布局、交互或重大改版走查核心操作和必要的边界场景，按需截图复核。避免全屏或重复截图，不因节省 Token 省略必要验证。需求管理可用 `npm run test:workflow`。不关闭或重启用户正在运行的程序。纯文案、微调颜色和注释只需核对差异，可跳过浏览器走查。
- 影响运行结果的 Go 或前端源码改动，收尾运行 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\local-update.ps1`，固定输出到 `build/Orvix.exe`。仅改文档、注释或测试可跳过。用户只要求编译时直接运行该脚本。仅在用户明确要求全量验证或正式发布时运行根目录的 `build.ps1`。
- 首次提示从 `build/run/Orvix.exe` 启动，后续提示点击「全局设置 → 重启并更新」。文件占用导致无法覆盖时提示退出旧版后重试，不强制结束进程。
- 在原回复中简述结果、自行决定的关键行为、可能遗漏的需求和未验证场景，空项省略。区分自动测试、浏览器走查和人工验收。默认不附图，仅在用户要求、发现视觉异常或需要用户判断视觉效果时展示截图。无法验证时说明原因。
