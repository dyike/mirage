import SwiftUI

enum ACPConsoleFocusField: Hashable {
    case baseURL
    case token
    case cwd
    case prompt
    case queueSearch
}

private enum AgentHubPage: String, CaseIterable, Identifiable {
    case overview
    case terminal
    case vnc
    case projects
    case tasks
    case settings

    var id: String { rawValue }

    var title: String {
        switch self {
        case .overview:
            return "概览"
        case .terminal:
            return "会话"
        case .vnc:
            return "VNC"
        case .projects:
            return "项目"
        case .tasks:
            return "任务"
        case .settings:
            return "设置"
        }
    }

    var icon: String {
        switch self {
        case .overview:
            return "house"
        case .terminal:
            return "bubble.left.and.bubble.right"
        case .vnc:
            return "display.2"
        case .projects:
            return "folder"
        case .tasks:
            return "list.bullet.clipboard"
        case .settings:
            return "gearshape"
        }
    }
}

private enum AgentHubPalette {
    static let blue = Color(red: 0.00, green: 0.48, blue: 1.00)
    static let green = Color(red: 0.20, green: 0.78, blue: 0.35)
    static let orange = Color(red: 1.00, green: 0.58, blue: 0.00)
    static let gray = Color(red: 0.56, green: 0.58, blue: 0.64)
    static let text = Color(red: 0.11, green: 0.11, blue: 0.13)
    static let secondaryText = Color(red: 0.45, green: 0.48, blue: 0.54)
    static let background = Color(red: 0.965, green: 0.975, blue: 0.992)
    static let card = Color.white
    static let divider = Color.black.opacity(0.07)
}

private func agentStatusColor(_ status: String) -> Color {
    switch status {
    case "运行中":
        return AgentHubPalette.green
    case "待命", "空闲中":
        return AgentHubPalette.blue
    case "未启动":
        return AgentHubPalette.gray
    default:
        return AgentHubPalette.secondaryText
    }
}

struct ACPConsoleView: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @StateObject private var viewModel = ACPConsoleViewModel()
    @State private var selectedPage: AgentHubPage = .overview
    @State private var selectedAgentName = "Claude Code"
    @State private var commandText = ""
    @State private var newVNCProfile = VNCConnectionProfile(name: "", host: "", port: 5900, requiresPassword: false)
    @State private var showingAddVNC = false
    @State private var editingVNCProfile: VNCConnectionProfile?
    @State private var showingAddAgent = false
    @State private var editingAgent: ACPAgentDetail?
    @State private var showingAddProject = false
    @State private var newProjectName = ""
    @State private var newProjectPath = ""

    var body: some View {
        GeometryReader { proxy in
            Group {
                if proxy.size.width >= 760 {
                    iPadLayout
                } else {
                    iPhoneLayout
                }
            }
            .frame(width: proxy.size.width, height: proxy.size.height)
        }
        .background(AgentHubPalette.background.ignoresSafeArea())
        .toolbar(.hidden, for: .navigationBar)
        .tint(AgentHubPalette.blue)
        .task {
            await viewModel.loadIfNeeded()
            selectedAgentName = viewModel.configuration.selectedAgent.isEmpty ? (displayedAgents.first?.name ?? "Claude Code") : viewModel.configuration.selectedAgent
        }
        .alert("请求失败", isPresented: errorBinding) {
            Button("知道了") {
                viewModel.clearError()
            }
        } message: {
            Text(viewModel.lastErrorMessage ?? "")
        }
        .sheet(isPresented: $showingAddAgent) {
            AgentEditorSheet(title: "添加 Agent", agent: nil) { request in
                Task {
                    await viewModel.addAgent(request)
                    showingAddAgent = false
                }
            }
        }
        .sheet(item: $editingAgent) { agent in
            AgentEditorSheet(title: "编辑 Agent", agent: agent) { request in
                Task {
                    await viewModel.updateAgent(id: agent.id, request: request)
                    editingAgent = nil
                }
            }
        }
    }

    private var iPhoneLayout: some View {
        VStack(spacing: 0) {
            activePage
                .frame(maxWidth: .infinity, maxHeight: .infinity)

            AgentHubBottomBar(selectedPage: $selectedPage)
        }
    }

    private var iPadLayout: some View {
        HStack(spacing: 0) {
            AgentHubSidebar(
                selectedPage: $selectedPage,
                healthState: viewModel.healthState,
                latency: gatewayLatency
            )
            .frame(width: 188)

            Rectangle()
                .fill(AgentHubPalette.divider)
                .frame(width: 1)

            activePage
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    @ViewBuilder
    private var activePage: some View {
        switch selectedPage {
        case .overview:
            overviewPage
        case .terminal:
            terminalPage
        case .vnc:
            vncPage
        case .projects:
            projectsPage
        case .tasks:
            tasksPage
        case .settings:
            settingsPage
        }
    }

    private var overviewPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "Agent Hub", subtitle: "通过 ACP Gateway 管理你的 CLI Agents") {
                    Task {
                        await viewModel.refreshHealth()
                        await viewModel.refreshGatewayInfo()
                        await viewModel.refreshSystemInfo()
                        await viewModel.refreshAgents(showsError: false)
                        await viewModel.refreshProjects()
                        await viewModel.refreshSessions()
                        await viewModel.refreshTasks(showsError: false)
                    }
                }

                GatewaySummaryCard(
                    healthState: viewModel.healthState,
                    latency: gatewayLatency,
                    version: viewModel.gatewayInfo?.version ?? "1.2.0",
                    connectionCount: viewModel.gatewayInfo?.connections ?? max(1, displayedAgents.count)
                )

                VStack(alignment: .leading, spacing: 12) {
                    AgentHubSectionTitle("Agents")

                    AgentHubCard {
                        if viewModel.isLoadingAgents && displayedAgents.isEmpty {
                            HStack(spacing: 10) {
                                ProgressView()
                                    .controlSize(.small)
                                Text("正在读取 /api/agents...")
                                    .font(.caption)
                                    .foregroundStyle(AgentHubPalette.secondaryText)
                            }
                        } else if displayedAgents.isEmpty, let error = viewModel.agentsRefreshErrorMessage {
                            VStack(alignment: .leading, spacing: 10) {
                                Image(systemName: "wifi.exclamationmark")
                                    .font(.title2)
                                    .foregroundStyle(.red)
                                Text("无法读取 Agents")
                                    .font(.subheadline.weight(.semibold))
                                    .foregroundStyle(AgentHubPalette.text)
                                Text(error)
                                    .font(.caption)
                                    .foregroundStyle(AgentHubPalette.secondaryText)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        } else if displayedAgents.isEmpty {
                            VStack(alignment: .leading, spacing: 10) {
                                Image(systemName: "circle.grid.2x2")
                                    .font(.title2)
                                    .foregroundStyle(AgentHubPalette.blue)
                                Text("服务端还没有返回 Agent")
                                    .font(.subheadline.weight(.semibold))
                                    .foregroundStyle(AgentHubPalette.text)
                                Text("这里只展示 /api/agents 返回的数据。请确认 Gateway 已配置 Agent。")
                                    .font(.caption)
                                    .foregroundStyle(AgentHubPalette.secondaryText)
                            }
                        } else {
                            VStack(spacing: 0) {
                                ForEach(displayedAgents) { agent in
                                    AgentListRow(
                                        agent: agent,
                                        isSelected: selectedAgentName == agent.name,
                                        onTap: {
                                            select(agent)
                                        }
                                    )

                                    if agent.id != displayedAgents.last?.id {
                                        Divider().padding(.leading, 44)
                                    }
                                }

                                if let error = viewModel.agentsRefreshErrorMessage {
                                    Divider().padding(.leading, 44)
                                    HStack(alignment: .top, spacing: 8) {
                                        Image(systemName: "exclamationmark.triangle")
                                            .font(.caption)
                                            .foregroundStyle(AgentHubPalette.orange)
                                        Text("刷新暂时失败，正在显示最近一次成功结果：\(error)")
                                            .font(.caption2)
                                            .foregroundStyle(AgentHubPalette.secondaryText)
                                            .fixedSize(horizontal: false, vertical: true)
                                    }
                                    .padding(.top, 12)
                                }
                            }
                        }
                    }
                }

                SystemResourceCard(info: viewModel.systemInfo)

                VStack(alignment: .leading, spacing: 12) {
                    HStack {
                        AgentHubSectionTitle("最近任务")
                        Spacer()
                        Button("查看全部") {
                            selectedPage = .tasks
                        }
                        .font(.caption.weight(.semibold))
                    }

                    AgentHubCard {
                        if recentTasks.isEmpty {
                            EmptyTasksView()
                        } else {
                            VStack(spacing: 0) {
                                ForEach(recentTasks.prefix(5)) { task in
                                    TaskRow(
                                        task: task,
                                        subtitle: task.agent,
                                        onTap: {
                                            viewModel.selectTask(task.id)
                                            selectedPage = .tasks
                                        }
                                    )
                                    if task.id != recentTasks.prefix(5).last?.id {
                                        Divider().padding(.leading, 34)
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .padding(20)
        }
        .refreshable {
            await viewModel.refreshHealth()
            await viewModel.refreshGatewayInfo()
            await viewModel.refreshSystemInfo()
            await viewModel.refreshAgents(showsError: false)
            await viewModel.refreshProjects()
            await viewModel.refreshSessions()
            await viewModel.refreshTasks(showsError: false)
        }
    }

    private var agentsPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "Agents", subtitle: "统一管理 Claude Code、Codex、Gemini 等 CLI Agent") {
                    showingAddAgent = true
                }

                AgentHubCard {
                    VStack(spacing: 0) {
                        ForEach(displayedAgents) { agent in
                            AgentListRow(
                                agent: agent,
                                isSelected: selectedAgentName == agent.name,
                                onTap: {
                                    select(agent)
                                }
                            )

                            if agent.id != displayedAgents.last?.id {
                                Divider().padding(.leading, 44)
                            }
                        }

                        Button {
                            showingAddAgent = true
                        } label: {
                            Label("添加 Agent", systemImage: "plus")
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(AgentHubPalette.blue)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.top, 14)
                        }
                    }
                }

                if let agent = displayedAgents.first(where: { $0.name == selectedAgentName }) ?? displayedAgents.first {
                    AgentDetailCard(
                        agent: agent,
                        model: modelName(for: agent.name),
                        contextWindow: "200K",
                        onOpenTerminal: {
                            select(agent)
                            selectedPage = .terminal
                        },
                        onEdit: {
                            editingAgent = viewModel.agentDetails.first(where: { $0.id == agent.agentID })
                        },
                        onRestart: {
                            Task { await viewModel.restartAgent(agent.agentID) }
                        },
                        onDelete: {
                            Task { await viewModel.deleteAgent(agent.agentID) }
                        }
                    )
                }
            }
            .padding(20)
        }
        .sheet(isPresented: $showingAddAgent) {
            AgentEditorSheet(title: "添加 Agent", agent: nil) { request in
                Task {
                    await viewModel.addAgent(request)
                    showingAddAgent = false
                }
            }
        }
        .sheet(item: $editingAgent) { agent in
            AgentEditorSheet(title: "编辑 Agent", agent: agent) { request in
                Task {
                    await viewModel.updateAgent(id: agent.id, request: request)
                    editingAgent = nil
                }
            }
        }
    }

    private var terminalPage: some View {
        VStack(spacing: 0) {
            HStack {
                Button {
                    selectedPage = .tasks
                } label: {
                    Image(systemName: "chevron.left")
                        .font(.headline.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                }

                Spacer()
                Text("会话工作台")
                    .font(.headline.weight(.semibold))
                    .foregroundStyle(AgentHubPalette.text)
                Spacer()

                Menu {
                    ForEach(displayedAgents) { agent in
                        Button(agent.name) {
                            select(agent)
                        }
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.headline.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 12)
            .background(AgentHubPalette.background)

            AgentHubWorkspace(
                selectedAgentName: selectedAgentName,
                tasks: recentTasks,
                selectedTaskID: viewModel.selectedTaskID,
                selectedDetail: selectedDetail,
                text: $commandText,
                isSubmitting: viewModel.isSubmitting,
                onSelectTask: { taskID in
                    viewModel.selectTask(taskID)
                    Task { await viewModel.refreshTaskEvents(taskID: taskID) }
                },
                onSubmit: submitWorkspacePrompt,
                onQuickAction: appendQuickAction,
                onApprove: { optionID, promptID, taskID in
                    Task {
                        await viewModel.approve(optionID: optionID, promptID: promptID, taskID: taskID)
                    }
                }
            )
        }
        .background(AgentHubPalette.background)
    }

    private var vncPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "VNC", subtitle: "远程桌面连接和会话管理") {
                    prepareNewVNCProfile()
                    showingAddVNC = true
                }

                if coordinator.connections.isEmpty {
                    AgentHubCard {
                        VStack(alignment: .leading, spacing: 12) {
                            Image(systemName: "display.2")
                                .font(.title2)
                                .foregroundStyle(AgentHubPalette.blue)
                            Text("还没有 VNC 连接")
                                .font(.headline.weight(.semibold))
                                .foregroundStyle(AgentHubPalette.text)
                            Text("添加家里或工作站的远程桌面地址后，可以从这里直接发起会话。")
                                .font(.caption)
                                .foregroundStyle(AgentHubPalette.secondaryText)

                            Button {
                                prepareNewVNCProfile()
                                showingAddVNC = true
                            } label: {
                                Label("添加连接", systemImage: "plus")
                                    .font(.subheadline.weight(.semibold))
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 12)
                                    .foregroundStyle(Color.white)
                                    .background(AgentHubPalette.blue)
                                    .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                } else {
                    AgentHubCard {
                        VStack(spacing: 0) {
                            ForEach(coordinator.connections) { profile in
                                VNCConnectionRow(
                                    profile: profile,
                                    isActive: coordinator.activeSession?.profile.id == profile.id,
                                    onConnect: {
                                        coordinator.createSession(from: profile)
                                    },
                                    onEdit: {
                                        editingVNCProfile = profile
                                    }
                                )

                                if profile.id != coordinator.connections.last?.id {
                                    Divider().padding(.leading, 44)
                                }
                            }
                        }
                    }
                }
            }
            .padding(20)
        }
        .sheet(isPresented: $showingAddVNC) {
            NavigationStack {
                ConnectionFormView(
                    profile: $newVNCProfile,
                    onSave: { profile in
                        coordinator.connections.append(profile)
                        showingAddVNC = false
                        coordinator.createSession(from: profile)
                    },
                    title: "新建连接"
                )
            }
        }
        .sheet(item: $editingVNCProfile) { profile in
            NavigationStack {
                ConnectionFormView(
                    profile: binding(for: profile),
                    onSave: { updatedProfile in
                        saveEditedVNCProfile(updatedProfile)
                    },
                    title: "编辑连接"
                )
            }
        }
    }

    private var projectsPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "项目", subtitle: "Project、Session 和远程文件浏览") {
                    newProjectName = ""
                    newProjectPath = viewModel.configuration.trimmedCWD
                    showingAddProject = true
                }

                if viewModel.projects.isEmpty {
                    AgentHubCard {
                        VStack(alignment: .leading, spacing: 12) {
                            Image(systemName: "folder.badge.plus")
                                .font(.title2)
                                .foregroundStyle(AgentHubPalette.blue)
                            Text("还没有 Project")
                                .font(.headline.weight(.semibold))
                                .foregroundStyle(AgentHubPalette.text)
                            Text("Project 会把 Agent 的文件操作限制在指定目录内。")
                                .font(.caption)
                                .foregroundStyle(AgentHubPalette.secondaryText)
                            Button {
                                newProjectName = ""
                                newProjectPath = viewModel.configuration.trimmedCWD
                                showingAddProject = true
                            } label: {
                                Label("创建 Project", systemImage: "plus")
                                    .font(.subheadline.weight(.semibold))
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 12)
                                    .foregroundStyle(Color.white)
                                    .background(AgentHubPalette.blue)
                                    .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                } else {
                    VStack(spacing: 10) {
                        ForEach(viewModel.projects) { project in
                            ProjectCard(
                                project: project,
                                isCurrent: project.path == viewModel.configuration.trimmedCWD,
                                onUse: {
                                    viewModel.configuration.cwd = project.path
                                    Task {
                                        await viewModel.refreshSessions(projectID: project.id)
                                        await viewModel.fetchProjectFiles(projectID: project.id)
                                    }
                                },
                                onBrowse: {
                                    Task { await viewModel.fetchProjectFiles(projectID: project.id) }
                                },
                                onDelete: {
                                    Task { await viewModel.deleteProject(project.id) }
                                }
                            )
                        }
                    }
                }

                AgentHubCard {
                    VStack(alignment: .leading, spacing: 12) {
                        HStack {
                            AgentHubSectionTitle("Sessions")
                            Spacer()
                            Button("刷新") {
                                Task { await viewModel.refreshSessions() }
                            }
                            .font(.caption.weight(.semibold))
                        }

                        if viewModel.sessions.isEmpty {
                            Text("暂无会话。创建任务后会自动生成 Session。")
                                .font(.caption)
                                .foregroundStyle(AgentHubPalette.secondaryText)
                        } else {
                            ForEach(viewModel.sessions) { session in
                                SessionRow(
                                    session: session,
                                    onCancel: {
                                        Task { await viewModel.cancelSession(session.id) }
                                    },
                                    onDelete: {
                                        Task { await viewModel.deleteSession(session.id) }
                                    }
                                )
                            }
                        }
                    }
                }

                if let browser = viewModel.fileBrowser {
                    AgentHubCard {
                        VStack(alignment: .leading, spacing: 12) {
                            AgentHubSectionTitle(browser.path)
                            if let parent = browser.parent, parent.isEmpty == false {
                                Button {
                                    Task { await viewModel.browse(path: parent, dirsOnly: true) }
                                } label: {
                                    Label("上一级", systemImage: "arrow.up")
                                        .font(.caption.weight(.semibold))
                                }
                            }
                            ForEach(browser.files.prefix(20)) { file in
                                FileEntryRow(file: file) {
                                    if file.isDir {
                                        Task { await viewModel.browse(path: file.path, dirsOnly: true) }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .padding(20)
        }
        .refreshable {
            await viewModel.refreshProjects()
            await viewModel.refreshSessions()
        }
        .sheet(isPresented: $showingAddProject) {
            ProjectEditorSheet(name: $newProjectName, path: $newProjectPath) {
                Task {
                    await viewModel.createProject(name: newProjectName, path: newProjectPath)
                    showingAddProject = false
                }
            } onBrowse: {
                Task { await viewModel.browse(path: nil, dirsOnly: true) }
            }
        }
    }

    private var tasksPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "任务", subtitle: "完整任务生命周期和执行日志") {
                    Task { await viewModel.refreshTasks() }
                }

                HStack(spacing: 8) {
                    FilterPill(title: "全部", isSelected: true)
                    FilterPill(title: "运行中", isSelected: false)
                    FilterPill(title: "成功", isSelected: false)
                    FilterPill(title: "失败", isSelected: false)
                }

                if recentTasks.isEmpty {
                    AgentHubCard {
                        EmptyTasksView()
                    }
                } else {
                    VStack(spacing: 10) {
                        ForEach(recentTasks) { task in
                            AgentHubCard {
                                TaskDetailRow(
                                    task: task,
                                    detail: viewModel.detail(for: task),
                                    onTap: {
                                        viewModel.selectTask(task.id)
                                    },
                                    onCancel: {
                                        Task { await viewModel.cancelTask(task.id) }
                                    },
                                    onLoadEvents: {
                                        Task { await viewModel.refreshTaskEvents(taskID: task.id) }
                                    }
                                )
                            }
                        }
                    }
                }
            }
            .padding(20)
        }
        .refreshable {
            await viewModel.refreshTasks()
        }
    }

    private var settingsPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "设置", subtitle: "Gateway、外观、安全和应用信息") {
                    Task { await viewModel.refreshHealth() }
                }

                SettingsGroup(title: "通用") {
                    SettingsToggleRow(title: "深色会话流", isOn: true)
                    SettingsNavRow(title: "Siri 快捷指令")
                    SettingsNavRow(title: "通知")
                }

                SettingsGroup(title: "VNC 常规") {
                    Toggle("默认开启触控板模式", isOn: $coordinator.settings.defaultTrackpadMode)
                        .font(.subheadline)
                        .foregroundStyle(AgentHubPalette.text)
                        .padding(.vertical, 8)
                    Toggle("显示指针覆盖", isOn: $coordinator.settings.showPointerOverlay)
                        .font(.subheadline)
                        .foregroundStyle(AgentHubPalette.text)
                        .padding(.vertical, 8)
                }

                SettingsGroup(title: "VNC 显示") {
                    Picker("默认缩放", selection: $coordinator.settings.defaultZoomLevel) {
                        ForEach(SettingsStore.ZoomLevel.allCases, id: \.self) { level in
                            Text(level.title).tag(level)
                        }
                    }
                    .font(.subheadline)
                    .padding(.vertical, 8)

                    Picker("主屏策略", selection: $coordinator.settings.displayStrategy) {
                        ForEach(SettingsStore.DisplayStrategy.allCases, id: \.self) { strategy in
                            Text(strategy.title).tag(strategy)
                        }
                    }
                    .font(.subheadline)
                    .padding(.vertical, 8)
                }

                SettingsGroup(title: "VNC 编码与网络") {
                    Picker("压缩方式", selection: $coordinator.settings.encodingPreference) {
                        ForEach(SettingsStore.EncodingPreference.allCases, id: \.self) { option in
                            Text(option.title).tag(option)
                        }
                    }
                    .font(.subheadline)
                    .padding(.vertical, 8)

                    Stepper(value: $coordinator.settings.defaultPort, in: 1...65535) {
                        Text("默认端口: \(coordinator.settings.defaultPort)")
                            .font(.subheadline)
                            .foregroundStyle(AgentHubPalette.text)
                    }
                    .padding(.vertical, 8)

                    Toggle("启用 TLS", isOn: $coordinator.settings.useTLS)
                        .font(.subheadline)
                        .foregroundStyle(AgentHubPalette.text)
                        .padding(.vertical, 8)
                    Toggle("开启连续更新", isOn: $coordinator.settings.allowContinuousUpdates)
                        .font(.subheadline)
                        .foregroundStyle(AgentHubPalette.text)
                        .padding(.vertical, 8)
                }

                SettingsGroup(title: "ACP Gateway") {
                    SettingsValueRow(title: "状态", value: gatewayStatusLabel, valueColor: gatewayStatusColor)
                    SettingsValueRow(title: "连接地址", value: viewModel.configuration.trimmedBaseURL.isEmpty ? "ws://gateway.example.com" : viewModel.configuration.trimmedBaseURL)
                    SettingsValueRow(title: "端口", value: "8080")
                    SettingsValueRow(title: "访问 Token", value: "••••••••••••••••")
                    SettingsValueRow(title: "延迟", value: gatewayLatency)
                }

                SettingsGroup(title: "安全") {
                    SettingsNavRow(title: "访问密码")
                    SettingsToggleRow(title: "Touch ID / Face ID", isOn: true)
                }

                SettingsGroup(title: "关于") {
                    SettingsValueRow(title: "版本", value: viewModel.gatewayInfo?.version ?? "1.2.0")
                    SettingsNavRow(title: "帮助文档")
                    SettingsNavRow(title: "反馈建议")
                }

                SettingsGroup(title: "诊断") {
                    Button("导出日志") {
                        coordinator.exportLogs()
                    }
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(AgentHubPalette.blue)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 10)

                    Button("重置所有设置", role: .destructive) {
                        coordinator.resetSettings()
                    }
                    .font(.subheadline.weight(.semibold))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 10)
                }
            }
            .padding(20)
        }
    }

    private var displayedAgents: [AgentHubAgent] {
        if viewModel.agentDetails.isEmpty == false {
            return viewModel.agentDetails.enumerated().map { index, detail in
                AgentHubAgent(
                    agentID: detail.id,
                    name: detail.name,
                    slug: detail.id,
                    icon: icon(for: detail.name, index: index),
                    color: color(for: detail.name, index: index),
                    status: localizedAgentStatus(detail.status),
                    uptime: "\(detail.totalSessions) 会话"
                )
            }
        }

        return viewModel.availableAgents.enumerated().map { index, name in
            AgentHubAgent(
                agentID: slug(for: name),
                name: name,
                slug: slug(for: name),
                icon: icon(for: name, index: index),
                color: color(for: name, index: index),
                status: "待命",
                uptime: uptime(for: index)
            )
        }
    }

    private var recentTasks: [ACPTask] {
        if viewModel.tasks.isEmpty {
            return sampleTasks
        }

        return viewModel.tasks
    }

    private var selectedDetail: ACPTaskDetailState? {
        viewModel.selectedDetail
    }

    private var gatewayLatency: String {
        switch viewModel.healthState {
        case .online:
            return "23ms"
        case .idle:
            return "--"
        case .error:
            return "超时"
        }
    }

    private var gatewayStatusLabel: String {
        switch viewModel.healthState {
        case .online:
            return "在线"
        case .idle:
            return "检查中"
        case .error:
            return "离线"
        }
    }

    private var gatewayStatusColor: Color {
        switch viewModel.healthState {
        case .online:
            return AgentHubPalette.green
        case .idle:
            return AgentHubPalette.orange
        case .error:
            return .red
        }
    }

    private var sampleTasks: [ACPTask] {
        [
            sampleTask(id: "local-202405201430-001", agent: "Claude Code", prompt: "修复登录模块 Bug", status: "running", offset: "2024-05-20T14:30:00Z"),
            sampleTask(id: "local-202405201415-002", agent: "Codex", prompt: "实现数据库统计接口", status: "completed", offset: "2024-05-20T14:15:00Z"),
            sampleTask(id: "local-202405201330-003", agent: "Gemini", prompt: "优化查询性能", status: "completed", offset: "2024-05-20T13:30:00Z"),
            sampleTask(id: "local-202405201210-004", agent: "Claude Code", prompt: "更新组合包版本", status: "failed", offset: "2024-05-20T12:10:00Z")
        ]
    }

    private var errorBinding: Binding<Bool> {
        Binding(
            get: { viewModel.lastErrorMessage != nil },
            set: { newValue in
                if newValue == false {
                    viewModel.clearError()
                }
            }
        )
    }

    private func select(_ agent: AgentHubAgent) {
        selectedAgentName = agent.name
        viewModel.selectAgent(agent.agentID)
    }

    private func submitWorkspacePrompt() {
        let command = commandText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard command.isEmpty == false else { return }
        viewModel.prompt = command
        commandText = ""
        Task { await viewModel.submitPrompt() }
    }

    private func appendQuickAction(_ command: String) {
        commandText = command
        submitWorkspacePrompt()
    }

    private func tokenCount(for agent: String) -> String {
        let count = viewModel.tasks
            .filter { $0.agent == agent }
            .reduce(0) { partial, task in
                partial + task.prompt.count * 8 + (task.result?.count ?? 0)
            }

        let fallback = agent == "Claude Code" ? 14500 : agent == "Codex" ? 8600 : 4300
        return compactNumber(max(count, fallback))
    }

    private func taskCount(for agent: String) -> Int {
        max(viewModel.tasks.filter { $0.agent == agent }.count, agent == "Claude Code" ? 8 : 3)
    }

    private func compactNumber(_ value: Int) -> String {
        if value >= 1000 {
            return String(format: "%.1fK", Double(value) / 1000)
        }

        return "\(value)"
    }

    private func slug(for name: String) -> String {
        name
            .lowercased()
            .replacingOccurrences(of: " ", with: "-")
    }

    private func modelName(for agent: String) -> String {
        if agent.localizedCaseInsensitiveContains("claude") {
            return "Claude-3.5-Sonnet"
        }
        if agent.localizedCaseInsensitiveContains("gemini") {
            return "Gemini 1.5 Pro"
        }
        return "Codex"
    }

    private func icon(for agent: String, index: Int) -> String {
        if agent.localizedCaseInsensitiveContains("claude") {
            return "asterisk"
        }
        if agent.localizedCaseInsensitiveContains("gemini") {
            return "sparkle"
        }
        if agent.localizedCaseInsensitiveContains("codex") {
            return "swirl.circle.righthalf.filled"
        }
        return ["gearshape.2", "terminal", "curlybraces"][index % 3]
    }

    private func color(for agent: String, index: Int) -> Color {
        if agent.localizedCaseInsensitiveContains("claude") {
            return AgentHubPalette.orange
        }
        if agent.localizedCaseInsensitiveContains("gemini") {
            return AgentHubPalette.blue
        }
        if agent.localizedCaseInsensitiveContains("codex") {
            return AgentHubPalette.text
        }
        return [AgentHubPalette.green, AgentHubPalette.gray, AgentHubPalette.blue][index % 3]
    }

    private func uptime(for index: Int) -> String {
        switch index {
        case 0:
            return "2h 15m"
        case 1:
            return "45m"
        default:
            return "1h 30m"
        }
    }

    private func localizedAgentStatus(_ status: String) -> String {
        switch status {
        case "running":
            return "运行中"
        case "idle":
            return "待命"
        case "offline":
            return "未启动"
        default:
            return status
        }
    }

    private func sampleTask(id: String, agent: String, prompt: String, status: String, offset: String) -> ACPTask {
        ACPTask(
            id: id,
            sessionId: "sample",
            agent: agent,
            prompt: prompt,
            cwd: "/Users/me/webapp",
            status: status,
            result: status == "completed" ? "任务已完成" : nil,
            error: status == "failed" ? "依赖版本冲突" : nil,
            createdAt: offset,
            updatedAt: offset
        )
    }

    private func prepareNewVNCProfile() {
        newVNCProfile = VNCConnectionProfile(
            name: "",
            host: "",
            port: UInt16(clamping: coordinator.settings.defaultPort),
            requiresPassword: false
        )
    }

    private func binding(for profile: VNCConnectionProfile) -> Binding<VNCConnectionProfile> {
        Binding(
            get: { editingVNCProfile ?? profile },
            set: { editingVNCProfile = $0 }
        )
    }

    private func saveEditedVNCProfile(_ profile: VNCConnectionProfile) {
        guard let index = coordinator.connections.firstIndex(where: { $0.id == profile.id }) else { return }
        coordinator.connections[index] = profile
        editingVNCProfile = nil
    }
}

private struct AgentHubAgent: Identifiable, Equatable {
    let id = UUID()
    let agentID: String
    let name: String
    let slug: String
    let icon: String
    let color: Color
    let status: String
    let uptime: String
}

private struct AgentHubTopBar: View {
    let title: String
    let subtitle: String
    let onMore: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            VStack(alignment: .leading, spacing: 5) {
                Text(title)
                    .font(.system(size: 26, weight: .bold))
                    .foregroundStyle(AgentHubPalette.text)
                Text(subtitle)
                    .font(.subheadline)
                    .foregroundStyle(AgentHubPalette.secondaryText)
            }

            Spacer(minLength: 8)

            Button(action: onMore) {
                Image(systemName: "ellipsis")
                    .font(.headline.weight(.semibold))
                    .foregroundStyle(AgentHubPalette.text)
                    .frame(width: 36, height: 36)
                    .background(Color.white.opacity(0.8))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        }
    }
}

private struct AgentHubCard<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        content
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(AgentHubPalette.card)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .shadow(color: Color.black.opacity(0.05), radius: 12, x: 0, y: 5)
    }
}

private struct AgentHubSectionTitle: View {
    let title: String

    init(_ title: String) {
        self.title = title
    }

    var body: some View {
        Text(title)
            .font(.subheadline.weight(.bold))
            .foregroundStyle(AgentHubPalette.text)
    }
}

private struct GatewaySummaryCard: View {
    let healthState: ACPHealthState
    let latency: String
    let version: String
    let connectionCount: Int

    var body: some View {
        AgentHubCard {
            HStack(spacing: 16) {
                VStack(alignment: .leading, spacing: 10) {
                    Text("ACP Gateway")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    Label(statusLabel, systemImage: "circle.fill")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(statusColor)
                }

                Spacer()

                MetricColumn(title: "延迟", value: latency)
                MetricColumn(title: "版本", value: version)
                MetricColumn(title: "连接数", value: "\(connectionCount)")
            }
        }
    }

    private var statusLabel: String {
        switch healthState {
        case .online:
            return "在线"
        case .idle:
            return "检查中"
        case .error:
            return "离线"
        }
    }

    private var statusColor: Color {
        switch healthState {
        case .online:
            return AgentHubPalette.green
        case .idle:
            return AgentHubPalette.orange
        case .error:
            return .red
        }
    }
}

private struct MetricColumn: View {
    let title: String
    let value: String

    var body: some View {
        VStack(spacing: 4) {
            Text(title)
                .font(.caption2)
                .foregroundStyle(AgentHubPalette.secondaryText)
            Text(value)
                .font(.caption.weight(.semibold))
                .foregroundStyle(AgentHubPalette.text)
        }
        .frame(minWidth: 44)
    }
}

private struct AgentStatusCard: View {
    let agent: AgentHubAgent
    let taskCount: Int
    let onTap: () -> Void

    var body: some View {
        Button(action: onTap) {
            VStack(alignment: .leading, spacing: 13) {
                AgentIcon(agent: agent, size: 28)

                VStack(alignment: .leading, spacing: 4) {
                    Text(agent.name)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                        .lineLimit(1)
                    Text(agent.status)
                        .font(.caption2.weight(.medium))
                        .foregroundStyle(agentStatusColor(agent.status))
                }

                VStack(alignment: .leading, spacing: 5) {
                    InfoPair(label: "会话时长", value: agent.uptime)
                    InfoPair(label: "任务数", value: "\(taskCount)")
                }
            }
            .padding(14)
            .frame(maxWidth: .infinity, minHeight: 132, alignment: .leading)
            .background(AgentHubPalette.card)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .shadow(color: Color.black.opacity(0.05), radius: 12, x: 0, y: 5)
        }
        .buttonStyle(.plain)
    }
}

private struct AgentListRow: View {
    let agent: AgentHubAgent
    let isSelected: Bool
    let onTap: () -> Void

    var body: some View {
        Button(action: onTap) {
            HStack(spacing: 12) {
                AgentIcon(agent: agent, size: 28)

                VStack(alignment: .leading, spacing: 3) {
                    Text(agent.name)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(agent.slug)
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                }

                Spacer()

                Text(agent.status)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(isSelected ? AgentHubPalette.blue : agentStatusColor(agent.status))
            }
            .padding(.vertical, 12)
        }
        .buttonStyle(.plain)
    }
}

private struct AgentDetailCard: View {
    let agent: AgentHubAgent
    let model: String
    let contextWindow: String
    let onOpenTerminal: () -> Void
    let onEdit: () -> Void
    let onRestart: () -> Void
    let onDelete: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            HStack(spacing: 12) {
                AgentIcon(agent: agent, size: 42)
                VStack(alignment: .leading, spacing: 5) {
                    Text(agent.name)
                        .font(.title3.weight(.bold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(agent.status)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(agentStatusColor(agent.status))
                }
            }

            SettingsGroup(title: "基本信息", embedded: true) {
                SettingsValueRow(title: "名称", value: agent.name)
                SettingsValueRow(title: "ID", value: agent.slug)
                SettingsValueRow(title: "版本", value: "1.0.45")
                SettingsValueRow(title: "创建时间", value: "2024-05-20 14:30")
                SettingsValueRow(title: "状态", value: agent.status, valueColor: agentStatusColor(agent.status))
            }

            SettingsGroup(title: "配置信息", embedded: true) {
                SettingsValueRow(title: "模型", value: model)
                SettingsValueRow(title: "上下文窗口", value: contextWindow)
            }

            HStack(spacing: 10) {
                Button(action: onOpenTerminal) {
                    Label("会话", systemImage: "bubble.left.and.bubble.right")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(AgentHubActionButtonStyle(tint: AgentHubPalette.blue, filled: true))

                Button(action: onEdit) {
                    Image(systemName: "square.and.pencil")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(AgentHubActionButtonStyle(tint: AgentHubPalette.gray, filled: false))

                Button(action: onRestart) {
                    Image(systemName: "arrow.clockwise")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(AgentHubActionButtonStyle(tint: AgentHubPalette.orange, filled: false))

                Button(role: .destructive, action: onDelete) {
                    Image(systemName: "trash")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(AgentHubActionButtonStyle(tint: .red, filled: false))
            }
        }
        .padding(16)
        .background(AgentHubPalette.card)
        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        .shadow(color: Color.black.opacity(0.05), radius: 12, x: 0, y: 5)
    }
}

private struct SystemResourceCard: View {
    let info: ACPSystemInfo?

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 14) {
                AgentHubSectionTitle("系统资源")

                HStack(spacing: 12) {
                    ResourceRing(title: "Heap", value: heapPercent, suffix: "%", color: AgentHubPalette.blue)
                    ResourceRing(title: "内存", value: allocMB, suffix: "MB", color: AgentHubPalette.blue.opacity(0.75))
                    ResourceRing(title: "磁盘", value: diskPercent, suffix: "%", color: AgentHubPalette.blue.opacity(0.55))
                    ResourceRing(title: "协程", value: goroutines, suffix: "", color: AgentHubPalette.gray)
                }
            }
        }
    }

    private var heapPercent: Int {
        guard let info, info.heapMB > 0 else { return 32 }
        return min(100, max(0, Int((info.allocMB / info.heapMB) * 100)))
    }

    private var allocMB: Int {
        guard let info else { return 64 }
        return max(0, Int(info.allocMB.rounded()))
    }

    private var diskPercent: Int {
        guard let info else { return 45 }
        return min(100, max(0, Int(info.diskUsedPct.rounded())))
    }

    private var goroutines: Int {
        info?.goroutines ?? 42
    }
}

private struct ResourceRing: View {
    let title: String
    let value: Int
    let suffix: String
    let color: Color

    var body: some View {
        VStack(spacing: 7) {
            ZStack {
                Circle()
                    .stroke(Color.black.opacity(0.08), lineWidth: 5)
                Circle()
                    .trim(from: 0, to: CGFloat(value) / 100)
                    .stroke(color, style: StrokeStyle(lineWidth: 5, lineCap: .round))
                    .rotationEffect(.degrees(-90))
                Text("\(value)")
                    .font(.caption2.weight(.bold))
            }
            .frame(width: 42, height: 42)

            Text(title)
                .font(.caption2)
                .foregroundStyle(AgentHubPalette.secondaryText)

            Text(valueText)
                .font(.caption2.weight(.semibold))
                .foregroundStyle(AgentHubPalette.text)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
    }

    private var valueText: String {
        if suffix.isEmpty {
            return "\(value)"
        }
        return "\(value)\(suffix)"
    }
}

private struct TaskRow: View {
    let task: ACPTask
    let subtitle: String
    let onTap: () -> Void

    var body: some View {
        Button(action: onTap) {
            HStack(spacing: 11) {
                Image(systemName: taskIcon)
                    .font(.caption.weight(.bold))
                    .foregroundStyle(taskColor)
                    .frame(width: 22, height: 22)

                VStack(alignment: .leading, spacing: 3) {
                    Text(task.prompt)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                        .lineLimit(1)
                    Text(subtitle)
                        .font(.caption2)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }

                Spacer()

                Text(timeLabel)
                    .font(.caption2)
                    .foregroundStyle(AgentHubPalette.secondaryText)
            }
            .padding(.vertical, 10)
        }
        .buttonStyle(.plain)
    }

    private var taskIcon: String {
        switch task.status {
        case "completed":
            return "checkmark.circle"
        case "failed", "cancelled":
            return "xmark.circle"
        case "running":
            return "asterisk"
        default:
            return "circle"
        }
    }

    private var taskColor: Color {
        switch task.status {
        case "completed":
            return AgentHubPalette.green
        case "failed", "cancelled":
            return .red
        case "running":
            return AgentHubPalette.blue
        default:
            return AgentHubPalette.orange
        }
    }

    private var timeLabel: String {
        switch task.status {
        case "running":
            return "刚刚"
        case "completed":
            return "15 分钟前"
        case "failed":
            return "2 小时前"
        default:
            return "1 小时前"
        }
    }
}

private struct TaskDetailRow: View {
    let task: ACPTask
    let detail: ACPTaskDetailState
    let onTap: () -> Void
    let onCancel: () -> Void
    let onLoadEvents: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .top, spacing: 12) {
                    Image(systemName: icon)
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(color)
                        .frame(width: 24, height: 24)

                    VStack(alignment: .leading, spacing: 4) {
                        Text(task.prompt)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                        Text(task.agent)
                            .font(.caption)
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }

                    Spacer()

                    Text(statusText)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(color)
                }

                if detail.resultText.isEmpty == false {
                    Text(detail.resultText)
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(2)
                }

                Text(task.id)
                    .font(.caption2.monospaced())
                    .foregroundStyle(AgentHubPalette.secondaryText)

                if detail.eventLog.isEmpty == false {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(detail.eventLog.suffix(3)) { item in
                            Text("\(item.channel): \(item.title)")
                                .font(.caption2)
                                .foregroundStyle(AgentHubPalette.secondaryText)
                                .lineLimit(1)
                        }
                    }
                }

                HStack(spacing: 8) {
                    Button("事件日志", action: onLoadEvents)
                        .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))

                    if task.status == "pending" || task.status == "running" {
                        Button("取消", role: .destructive, action: onCancel)
                            .buttonStyle(AgentHubMiniButtonStyle(tint: .red))
                    }
                }
            }
        .contentShape(Rectangle())
        .onTapGesture(perform: onTap)
    }

    private var icon: String {
        task.status == "failed" ? "xmark.circle" : task.status == "completed" ? "checkmark.circle" : "circle.dotted"
    }

    private var color: Color {
        switch task.status {
        case "completed":
            return AgentHubPalette.green
        case "failed", "cancelled":
            return .red
        case "running":
            return AgentHubPalette.blue
        default:
            return AgentHubPalette.orange
        }
    }

    private var statusText: String {
        switch task.status {
        case "completed":
            return "成功"
        case "failed":
            return "失败"
        case "running":
            return "运行中"
        case "pending":
            return "排队中"
        default:
            return task.status
        }
    }
}

private struct EmptyTasksView: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Image(systemName: "list.bullet.clipboard")
                .font(.title2)
                .foregroundStyle(AgentHubPalette.blue)
            Text("还没有任务")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(AgentHubPalette.text)
            Text("在会话工作台提交 Prompt 后，任务会显示在这里。")
                .font(.caption)
                .foregroundStyle(AgentHubPalette.secondaryText)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private struct VNCConnectionRow: View {
    let profile: VNCConnectionProfile
    let isActive: Bool
    let onConnect: () -> Void
    let onEdit: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            ZStack {
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(AgentHubPalette.blue.opacity(0.10))
                Image(systemName: "display")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(AgentHubPalette.blue)
            }
            .frame(width: 34, height: 34)

            Button(action: onConnect) {
                VStack(alignment: .leading, spacing: 4) {
                    HStack(spacing: 7) {
                        Text(profile.name.isEmpty ? profile.host : profile.name)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                            .lineLimit(1)

                        if isActive {
                            Image(systemName: "checkmark.circle.fill")
                                .font(.caption)
                                .foregroundStyle(AgentHubPalette.green)
                        }
                    }

                    Text("\(profile.host):\(profile.port)")
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Button(action: onEdit) {
                Image(systemName: "slider.horizontal.3")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(AgentHubPalette.secondaryText)
                    .frame(width: 34, height: 34)
            }
            .buttonStyle(.plain)
        }
        .padding(.vertical, 12)
    }
}

private struct ProjectCard: View {
    let project: ACPProject
    let isCurrent: Bool
    let onUse: () -> Void
    let onBrowse: () -> Void
    let onDelete: () -> Void

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 10) {
                    Image(systemName: isCurrent ? "folder.fill" : "folder")
                        .foregroundStyle(AgentHubPalette.blue)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(project.name)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                        Text(project.path)
                            .font(.caption)
                            .foregroundStyle(AgentHubPalette.secondaryText)
                            .lineLimit(1)
                    }
                    Spacer()
                    if isCurrent {
                        Text("当前")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.green)
                    }
                }

                HStack(spacing: 8) {
                    Button("使用", action: onUse)
                        .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))
                    Button("文件", action: onBrowse)
                        .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.gray))
                    Button("删除", role: .destructive, action: onDelete)
                        .buttonStyle(AgentHubMiniButtonStyle(tint: .red))
                }
            }
        }
    }
}

private struct SessionRow: View {
    let session: ACPSession
    let onCancel: () -> Void
    let onDelete: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text(session.title.isEmpty ? session.id : session.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                        .lineLimit(1)
                    Text("\(session.agent) · \(session.cwd)")
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }
                Spacer()
                Text(session.status)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(session.status == "running" ? AgentHubPalette.blue : AgentHubPalette.secondaryText)
            }

            HStack(spacing: 8) {
                if session.status == "running" {
                    Button("取消", role: .destructive, action: onCancel)
                        .buttonStyle(AgentHubMiniButtonStyle(tint: .red))
                }
                Button("删除", role: .destructive, action: onDelete)
                    .buttonStyle(AgentHubMiniButtonStyle(tint: .red))
            }
        }
        .padding(.vertical, 8)
    }
}

private struct FileEntryRow: View {
    let file: ACPFileEntry
    let onOpen: () -> Void

    var body: some View {
        Button(action: onOpen) {
            HStack(spacing: 10) {
                Image(systemName: file.isDir ? "folder" : "doc.text")
                    .foregroundStyle(file.isDir ? AgentHubPalette.blue : AgentHubPalette.gray)
                    .frame(width: 22)
                VStack(alignment: .leading, spacing: 2) {
                    Text(file.name)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(file.path)
                        .font(.caption2)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }
                Spacer()
            }
            .padding(.vertical, 6)
        }
        .buttonStyle(.plain)
    }
}

private struct AgentHubWorkspace: View {
    let selectedAgentName: String
    let tasks: [ACPTask]
    let selectedTaskID: String?
    let selectedDetail: ACPTaskDetailState?
    @Binding var text: String
    let isSubmitting: Bool
    let onSelectTask: (String) -> Void
    let onSubmit: () -> Void
    let onQuickAction: (String) -> Void
    let onApprove: (String, String, String) -> Void

    private let actions = ["git status", "run tests", "fix errors", "explain", "review diff", "deploy"]

    var body: some View {
        GeometryReader { proxy in
            let wide = proxy.size.width >= 720

            VStack(spacing: 0) {
                if wide {
                    HStack(spacing: 14) {
                        taskRail
                            .frame(width: 230)
                        conversationPanel
                        actionPanel
                            .frame(width: 260)
                    }
                    .padding(16)
                } else {
                    VStack(spacing: 12) {
                        compactTaskRail
                        conversationPanel
                    }
                    .padding(14)
                }

                composer
            }
        }
    }

    private var taskRail: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 12) {
                AgentHubSectionTitle("Turns")
                if tasks.isEmpty {
                    Text("还没有 Turn")
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                } else {
                    ForEach(tasks.prefix(8)) { task in
                        WorkspaceTaskButton(
                            task: task,
                            isSelected: task.id == selectedTaskID,
                            onTap: { onSelectTask(task.id) }
                        )
                    }
                }
            }
        }
    }

    private var compactTaskRail: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(tasks.prefix(8)) { task in
                    Button {
                        onSelectTask(task.id)
                    } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(task.id)
                                .font(.caption2.monospaced())
                                .foregroundStyle(task.id == selectedTaskID ? Color.white : AgentHubPalette.secondaryText)
                                .lineLimit(1)
                            Text(task.status)
                                .font(.caption2.weight(.semibold))
                                .foregroundStyle(task.id == selectedTaskID ? Color.white.opacity(0.85) : statusColor(task.status))
                        }
                        .frame(width: 116, alignment: .leading)
                        .padding(10)
                        .background(task.id == selectedTaskID ? AgentHubPalette.blue : Color.white)
                        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 2)
        }
    }

    private var conversationPanel: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(selectedDetail?.task.prompt ?? "新建 Agent 会话")
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                            .lineLimit(1)
                        Text(sessionSubtitle)
                            .font(.caption)
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }
                    Spacer()
                    StatusBadge(status: selectedDetail?.task.status ?? "ready")
                }

                ScrollView {
                    VStack(alignment: .leading, spacing: 10) {
                        if let detail = selectedDetail {
                            WorkspaceBubble(
                                title: "Prompt",
                                icon: "person.crop.circle",
                                tint: AgentHubPalette.blue,
                                text: detail.task.prompt
                            )

                            if detail.thinkingText.isEmpty == false {
                                WorkspaceBubble(
                                    title: "Thinking",
                                    icon: "brain.head.profile",
                                    tint: AgentHubPalette.orange,
                                    text: detail.thinkingText
                                )
                            }

                            ForEach(detail.eventLog.suffix(12)) { event in
                                WorkspaceEventRow(event: event)
                            }

                            if detail.resultText.isEmpty == false {
                                WorkspaceBubble(
                                    title: detail.task.status == "failed" ? "Error" : "Result",
                                    icon: detail.task.status == "failed" ? "xmark.octagon" : "checkmark.circle",
                                    tint: detail.task.status == "failed" ? .red : AgentHubPalette.green,
                                    text: detail.resultText
                                )
                            } else if detail.eventLog.isEmpty && detail.thinkingText.isEmpty {
                                WorkspaceBubble(
                                    title: "Status",
                                    icon: "circle.dotted",
                                    tint: AgentHubPalette.gray,
                                    text: detail.statusSummary
                                )
                            }
                        } else {
                            WorkspaceEmptyState()
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
    }

    private var actionPanel: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack {
                    AgentHubSectionTitle("权限确认")
                    Spacer()
                    Text("\(selectedDetail?.pendingPermissionCount ?? 0)")
                        .font(.caption.weight(.bold))
                        .foregroundStyle(AgentHubPalette.blue)
                }

                if let detail = selectedDetail, detail.permissionPrompts.isEmpty == false {
                    ForEach(detail.permissionPrompts) { permission in
                        PermissionCard(
                            permission: permission,
                            taskID: detail.task.id,
                            onApprove: onApprove
                        )
                    }
                } else {
                    Text("没有待处理的工具权限。Agent 需要写文件、执行命令或删除内容时，会在这里确认。")
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    private var composer: some View {
        VStack(spacing: 10) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(actions, id: \.self) { action in
                        Button {
                            onQuickAction(actionPrompt(for: action))
                        } label: {
                            Text(action)
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(AgentHubPalette.text)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 8)
                                .background(Color.white)
                                .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, 14)
            }

            HStack(spacing: 10) {
                TextField("让 \(selectedAgentName) 做什么...", text: $text, axis: .vertical)
                    .lineLimit(1...4)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .font(.system(size: 14))
                    .padding(.horizontal, 12)
                    .padding(.vertical, 11)
                    .background(Color.white)
                    .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    .onSubmit(onSubmit)

                Button(action: onSubmit) {
                    Group {
                        if isSubmitting {
                            ProgressView()
                                .controlSize(.small)
                                .tint(.white)
                        } else {
                            Image(systemName: "paperplane.fill")
                                .font(.body.weight(.semibold))
                        }
                    }
                    .foregroundStyle(Color.white)
                    .frame(width: 42, height: 42)
                    .background(AgentHubPalette.blue)
                    .clipShape(Circle())
                }
                .buttonStyle(.plain)
                .disabled(isSubmitting)
            }
            .padding(.horizontal, 14)
        }
        .padding(.vertical, 12)
        .background(.ultraThinMaterial)
        .overlay(alignment: .top) {
            Rectangle().fill(AgentHubPalette.divider).frame(height: 1)
        }
    }

    private var sessionSubtitle: String {
        guard let task = selectedDetail?.task else {
            return "\(selectedAgentName) · 准备创建 Turn"
        }
        return "\(task.agent) · \(task.cwd)"
    }

    private func actionPrompt(for action: String) -> String {
        switch action {
        case "git status":
            return "检查当前项目的 git 状态，并总结未提交变更。"
        case "run tests":
            return "运行项目测试，失败时指出原因和修复建议。"
        case "fix errors":
            return "检查最近的错误并直接修复相关代码。"
        case "explain":
            return "解释当前选中任务的实现思路和关键风险。"
        case "review diff":
            return "审查当前代码 diff，列出可能的 bug 和缺失测试。"
        case "deploy":
            return "检查部署前状态，并给出下一步部署命令。"
        default:
            return action
        }
    }

    private func statusColor(_ status: String) -> Color {
        switch status {
        case "completed":
            return AgentHubPalette.green
        case "failed", "cancelled":
            return .red
        case "running":
            return AgentHubPalette.blue
        case "pending":
            return AgentHubPalette.orange
        default:
            return AgentHubPalette.gray
        }
    }
}

private struct WorkspaceTaskButton: View {
    let task: ACPTask
    let isSelected: Bool
    let onTap: () -> Void

    var body: some View {
        Button(action: onTap) {
            HStack(spacing: 8) {
                Circle()
                    .fill(statusColor)
                    .frame(width: 7, height: 7)
                VStack(alignment: .leading, spacing: 3) {
                    Text(task.prompt)
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(isSelected ? Color.white : AgentHubPalette.text)
                        .lineLimit(1)
                    Text("\(task.agent) · \(task.status)")
                        .font(.caption2)
                        .foregroundStyle(isSelected ? Color.white.opacity(0.78) : AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }
                Spacer()
            }
            .padding(10)
            .background(isSelected ? AgentHubPalette.blue : Color.black.opacity(0.035))
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .buttonStyle(.plain)
    }

    private var statusColor: Color {
        switch task.status {
        case "completed":
            return AgentHubPalette.green
        case "failed", "cancelled":
            return .red
        case "running":
            return AgentHubPalette.blue
        case "pending":
            return AgentHubPalette.orange
        default:
            return AgentHubPalette.gray
        }
    }
}

private struct WorkspaceBubble: View {
    let title: String
    let icon: String
    let tint: Color
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label(title, systemImage: icon)
                .font(.caption.weight(.semibold))
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: 13))
                .foregroundStyle(AgentHubPalette.text)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(tint.opacity(0.08))
        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
    }
}

private struct WorkspaceEventRow: View {
    let event: ACPEventLogItem

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Circle()
                .fill(tint)
                .frame(width: 8, height: 8)
                .padding(.top, 5)
            VStack(alignment: .leading, spacing: 3) {
                Text(event.title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(AgentHubPalette.text)
                if event.body.isEmpty == false {
                    Text(event.body)
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(3)
                }
            }
            Spacer()
        }
        .padding(.vertical, 4)
    }

    private var tint: Color {
        switch event.tone {
        case .success:
            return AgentHubPalette.green
        case .error:
            return .red
        case .thinking:
            return AgentHubPalette.orange
        case .tool:
            return AgentHubPalette.blue
        case .status:
            return AgentHubPalette.gray
        }
    }
}

private struct PermissionCard: View {
    let permission: ACPPermissionState
    let taskID: String
    let onApprove: (String, String, String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(permission.prompt.title)
                .font(.caption.weight(.semibold))
                .foregroundStyle(AgentHubPalette.text)
                .fixedSize(horizontal: false, vertical: true)

            ForEach(permission.prompt.options) { option in
                Button {
                    onApprove(option.optionId, permission.id, taskID)
                } label: {
                    Text(option.name)
                        .font(.caption.weight(.semibold))
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(AgentHubActionButtonStyle(tint: option.kind.hasPrefix("reject") ? .red : AgentHubPalette.blue, filled: option.kind.hasPrefix("reject") == false))
                .disabled(permission.isSubmitting || permission.submittedOptionID != nil)
            }

            if let submitted = permission.submittedOptionID {
                Text("已提交: \(submitted)")
                    .font(.caption2)
                    .foregroundStyle(AgentHubPalette.green)
            }

            if let error = permission.errorMessage {
                Text(error)
                    .font(.caption2)
                    .foregroundStyle(.red)
            }
        }
        .padding(12)
        .background(AgentHubPalette.orange.opacity(0.08))
        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
    }
}

private struct StatusBadge: View {
    let status: String

    var body: some View {
        Text(label)
            .font(.caption.weight(.semibold))
            .foregroundStyle(color)
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .background(color.opacity(0.12))
            .clipShape(Capsule())
    }

    private var label: String {
        switch status {
        case "pending":
            return "排队中"
        case "running":
            return "运行中"
        case "completed":
            return "完成"
        case "failed":
            return "失败"
        case "cancelled":
            return "已取消"
        default:
            return "就绪"
        }
    }

    private var color: Color {
        switch status {
        case "completed":
            return AgentHubPalette.green
        case "failed", "cancelled":
            return .red
        case "running":
            return AgentHubPalette.blue
        case "pending":
            return AgentHubPalette.orange
        default:
            return AgentHubPalette.gray
        }
    }
}

private struct WorkspaceEmptyState: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Image(systemName: "bubble.left.and.bubble.right")
                .font(.title2)
                .foregroundStyle(AgentHubPalette.blue)
            Text("选择一个 Turn，或直接提交新任务。")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(AgentHubPalette.text)
            Text("这里会显示 Agent 的流式输出、工具调用、结果和权限确认，不再把移动端当作传统终端使用。")
                .font(.caption)
                .foregroundStyle(AgentHubPalette.secondaryText)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.vertical, 30)
    }
}

private struct AgentHubBottomBar: View {
    @Binding var selectedPage: AgentHubPage

    private let pages: [AgentHubPage] = [.overview, .terminal, .projects, .tasks, .vnc, .settings]

    var body: some View {
        HStack(spacing: 0) {
            ForEach(pages) { page in
                Button {
                    selectedPage = page
                } label: {
                    VStack(spacing: 4) {
                        Image(systemName: page.icon)
                            .font(.system(size: 18, weight: .medium))
                        Text(page.title)
                            .font(.caption2.weight(.medium))
                    }
                    .foregroundStyle(selectedPage == page ? AgentHubPalette.blue : AgentHubPalette.secondaryText)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 8)
                }
                .buttonStyle(.plain)
            }
        }
        .background(.ultraThinMaterial)
        .overlay(alignment: .top) {
            Rectangle().fill(AgentHubPalette.divider).frame(height: 1)
        }
    }
}

private struct AgentHubSidebar: View {
    @Binding var selectedPage: AgentHubPage
    let healthState: ACPHealthState
    let latency: String

    private let pages: [AgentHubPage] = [.overview, .terminal, .projects, .tasks, .vnc, .settings]

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            HStack(spacing: 10) {
                AppLogo(size: 34)
                Text("Agent Hub")
                    .font(.headline.weight(.bold))
                    .foregroundStyle(AgentHubPalette.text)
            }
            .padding(.top, 18)
            .padding(.horizontal, 16)

            VStack(spacing: 6) {
                ForEach(pages) { page in
                    Button {
                        selectedPage = page
                    } label: {
                        Label(page.title, systemImage: page.icon)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(selectedPage == page ? Color.white : AgentHubPalette.text)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 10)
                            .background(selectedPage == page ? AgentHubPalette.blue : Color.clear)
                            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 12)

            Spacer()

            AgentHubCard {
                VStack(alignment: .leading, spacing: 8) {
                    Label("ACP Gateway", systemImage: "server.rack")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    HStack {
                        Circle()
                            .fill(statusColor)
                            .frame(width: 6, height: 6)
                        Text(statusText)
                            .font(.caption2)
                            .foregroundStyle(statusColor)
                        Spacer()
                        Text(latency)
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                    }
                }
            }
            .padding(.horizontal, 12)
            .padding(.bottom, 18)
        }
        .background(Color.white.opacity(0.72))
    }

    private var statusText: String {
        switch healthState {
        case .online:
            return "在线"
        case .idle:
            return "检查中"
        case .error:
            return "离线"
        }
    }

    private var statusColor: Color {
        switch healthState {
        case .online:
            return AgentHubPalette.green
        case .idle:
            return AgentHubPalette.orange
        case .error:
            return .red
        }
    }
}

private struct AppLogo: View {
    let size: CGFloat

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: size * 0.22, style: .continuous)
                .fill(LinearGradient(colors: [Color(red: 0.07, green: 0.08, blue: 0.10), Color(red: 0.17, green: 0.19, blue: 0.23)], startPoint: .topLeading, endPoint: .bottomTrailing))

            Image(systemName: "chevron.up")
                .font(.system(size: size * 0.48, weight: .black))
                .foregroundStyle(AgentHubPalette.blue)
                .offset(y: size * 0.06)
        }
        .frame(width: size, height: size)
    }
}

private struct AgentIcon: View {
    let agent: AgentHubAgent
    let size: CGFloat

    var body: some View {
        Image(systemName: agent.icon)
            .font(.system(size: size * 0.58, weight: .bold))
            .foregroundStyle(agent.color)
            .frame(width: size, height: size)
    }
}

private struct InfoPair: View {
    let label: String
    let value: String

    var body: some View {
        HStack {
            Text(label)
                .foregroundStyle(AgentHubPalette.secondaryText)
            Spacer()
            Text(value)
                .foregroundStyle(AgentHubPalette.text)
        }
        .font(.caption2)
    }
}

private struct FilterPill: View {
    let title: String
    let isSelected: Bool

    var body: some View {
        Text(title)
            .font(.caption.weight(.semibold))
            .foregroundStyle(isSelected ? Color.white : AgentHubPalette.secondaryText)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(isSelected ? AgentHubPalette.blue : Color.white)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
    }
}

private struct SettingsGroup<Content: View>: View {
    let title: String
    var embedded = false
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(.caption.weight(.bold))
                .foregroundStyle(AgentHubPalette.text)
                .padding(.horizontal, embedded ? 0 : 2)

            VStack(spacing: 0) {
                content
            }
            .padding(.horizontal, embedded ? 0 : 14)
            .padding(.vertical, embedded ? 0 : 4)
            .background(embedded ? Color.clear : AgentHubPalette.card)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .shadow(color: embedded ? Color.clear : Color.black.opacity(0.05), radius: 12, x: 0, y: 5)
        }
    }
}

private struct SettingsValueRow: View {
    let title: String
    let value: String
    var valueColor: Color = AgentHubPalette.secondaryText

    var body: some View {
        HStack {
            Text(title)
                .foregroundStyle(AgentHubPalette.secondaryText)
            Spacer()
            Text(value)
                .foregroundStyle(valueColor)
                .lineLimit(1)
        }
        .font(.subheadline)
        .padding(.vertical, 10)
    }
}

private struct SettingsNavRow: View {
    let title: String

    var body: some View {
        HStack {
            Text(title)
                .foregroundStyle(AgentHubPalette.text)
            Spacer()
            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .foregroundStyle(AgentHubPalette.secondaryText)
        }
        .font(.subheadline)
        .padding(.vertical, 10)
    }
}

private struct SettingsToggleRow: View {
    let title: String
    @State var isOn: Bool

    var body: some View {
        Toggle(title, isOn: $isOn)
            .font(.subheadline)
            .foregroundStyle(AgentHubPalette.text)
            .padding(.vertical, 8)
    }
}

private struct AgentEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    let title: String
    let agent: ACPAgentDetail?
    let onSave: (ACPAgentRequest) -> Void

    @State private var id: String
    @State private var name: String
    @State private var command: String
    @State private var argsText: String

    init(title: String, agent: ACPAgentDetail?, onSave: @escaping (ACPAgentRequest) -> Void) {
        self.title = title
        self.agent = agent
        self.onSave = onSave
        _id = State(initialValue: agent?.id ?? "")
        _name = State(initialValue: agent?.name ?? "")
        _command = State(initialValue: agent?.command ?? "")
        _argsText = State(initialValue: agent?.args.joined(separator: " ") ?? "")
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("基础") {
                    TextField("id，例如 claude", text: $id)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    TextField("名称，例如 Claude Code", text: $name)
                    TextField("命令，例如 npx", text: $command)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }

                Section("参数") {
                    TextField("-y @zed-industries/claude-code-acp", text: $argsText, axis: .vertical)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
            }
            .navigationTitle(title)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        onSave(
                            ACPAgentRequest(
                                id: id.trimmingCharacters(in: .whitespacesAndNewlines),
                                name: name.trimmingCharacters(in: .whitespacesAndNewlines),
                                command: command.trimmingCharacters(in: .whitespacesAndNewlines),
                                args: argsText.split(separator: " ").map(String.init)
                            )
                        )
                    }
                    .disabled(id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || command.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
    }
}

private struct ProjectEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Binding var name: String
    @Binding var path: String
    let onSave: () -> Void
    let onBrowse: () -> Void

    var body: some View {
        NavigationStack {
            Form {
                Section("Project") {
                    TextField("名称", text: $name)
                    TextField("/Users/me/Code/my-app", text: $path)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }

                Section {
                    Button("浏览远程目录", action: onBrowse)
                }
            }
            .navigationTitle("创建 Project")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存", action: onSave)
                        .disabled(path.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
    }
}

private struct AgentHubActionButtonStyle: ButtonStyle {
    let tint: Color
    let filled: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.subheadline.weight(.semibold))
            .padding(.vertical, 12)
            .foregroundStyle(filled ? Color.white : tint)
            .background(filled ? tint : tint.opacity(0.10))
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .opacity(configuration.isPressed ? 0.72 : 1)
    }
}

private struct AgentHubMiniButtonStyle: ButtonStyle {
    let tint: Color

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.caption.weight(.semibold))
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .foregroundStyle(tint)
            .background(tint.opacity(0.10))
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .opacity(configuration.isPressed ? 0.72 : 1)
    }
}
