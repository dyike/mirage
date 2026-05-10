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
    case usage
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
        case .usage:
            return "用量"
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
        case .usage:
            return "chart.bar.xaxis"
        case .settings:
            return "gearshape"
        }
    }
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
    @State private var showingAddSession = false
    @State private var showingAddProfile = false
    @State private var editingProfile: ACPProfile?
    @State private var sessionDraftProjectID = ""
    @State private var sessionDraftProfileID = ""
    @State private var sessionDraftAgent = ""
    @State private var sessionDraftTitle = ""
    @State private var newProjectName = ""
    @State private var newProjectPath = ""

    var body: some View {
        GeometryReader { proxy in
            Group {
                if proxy.size.width >= 760 {
                    iPadLayout(width: proxy.size.width)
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
        .sheet(isPresented: $showingAddProfile) {
            ProfileEditorSheet(profile: nil, agents: displayedAgents) { request in
                Task {
                    if await viewModel.saveProfile(id: nil, request: request) {
                        showingAddProfile = false
                    }
                }
            }
        }
        .sheet(item: $editingProfile) { profile in
            ProfileEditorSheet(profile: profile, agents: displayedAgents) { request in
                Task {
                    if await viewModel.saveProfile(id: profile.id, request: request) {
                        editingProfile = nil
                    }
                }
            } onDelete: {
                Task {
                    await viewModel.deleteProfile(profile.id)
                    editingProfile = nil
                }
            }
        }
        .sheet(isPresented: $showingAddSession) {
            SessionEditorSheet(
                projects: viewModel.projects,
                profiles: viewModel.profiles,
                agents: displayedAgents,
                projectID: $sessionDraftProjectID,
                profileID: $sessionDraftProfileID,
                agentID: $sessionDraftAgent,
                title: $sessionDraftTitle
            ) {
                Task {
                    let profile = viewModel.profiles.first { $0.id == sessionDraftProfileID }
                    let agent = profile?.agentId ?? sessionDraftAgent
                    if await viewModel.createSession(
                        projectID: sessionDraftProjectID,
                        agent: agent,
                        profileID: sessionDraftProfileID.isEmpty ? nil : sessionDraftProfileID,
                        title: sessionDraftTitle.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : sessionDraftTitle
                    ) {
                        showingAddSession = false
                        selectedPage = .terminal
                    }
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

    private func iPadLayout(width: CGFloat) -> some View {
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

            if width >= 1040, selectedPage != .usage {
                Rectangle()
                    .fill(AgentHubPalette.divider)
                    .frame(width: 1)

                TokenUsagePanel(
                    overview: viewModel.tokenkitOverview,
                    isSyncing: viewModel.isSyncingTokenUsage,
                    selectedDays: viewModel.tokenUsageDays,
                    compact: true
                ) {
                    Task { await viewModel.syncTokenUsage() }
                } onDaysChange: { days in
                    Task { await viewModel.setTokenUsageDays(days) }
                }
                .frame(width: 320)
            }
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
        case .usage:
            usagePage
        case .settings:
            settingsPage
        }
    }

    private var overviewPage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                AgentHubTopBar(title: "Overview", subtitle: "Who is running, where it runs, and what was asked.") {
                    Task {
                        await viewModel.refreshHealth()
                        await viewModel.refreshGatewayInfo()
                        await viewModel.refreshSystemInfo()
                        await viewModel.refreshAgents(showsError: false)
                        await viewModel.refreshProfiles()
                        await viewModel.refreshProjects()
                        await viewModel.refreshSessions()
                        await viewModel.refreshTokenkitOverview(showsError: false)
                    }
                }

                HStack(alignment: .top, spacing: 16) {
                    GatewayMetricsCard(
                        healthState: viewModel.healthState,
                        latency: gatewayLatency,
                        version: viewModel.gatewayInfo?.version ?? "1.2.0",
                        connectionCount: viewModel.gatewayInfo?.connections ?? max(1, displayedAgents.count),
                        cwd: viewModel.sessions.first?.cwd ?? "—"
                    )
                    TodayRunsCard(sessions: viewModel.sessions, tokensSummary: tokensTotalLabel)
                }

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
                        AgentHubSectionTitle("最近 Session")
                        Spacer()
                        Button("查看全部") {
                            selectedPage = .projects
                        }
                        .font(.caption.weight(.semibold))
                    }

                    AgentHubCard {
                        if recentSessions.isEmpty {
                            Text("No sessions yet")
                                .font(.caption)
                                .foregroundStyle(AgentHubPalette.secondaryText)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(.vertical, 8)
                        } else {
                            VStack(spacing: 0) {
                                ForEach(recentSessions.prefix(5)) { session in
                                    WebSessionRow(
                                        session: session,
                                        isSelected: session.id == viewModel.selectedSessionID,
                                        showsAgent: true,
                                        onOpen: { openSession(session) },
                                        onDelete: { Task { await viewModel.deleteSession(session.id) } }
                                    )
                                    if session.id != recentSessions.prefix(5).last?.id {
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
            HStack(spacing: 12) {
                Button {
                    selectedPage = .projects
                } label: {
                    Image(systemName: "chevron.left")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.text)
                        .frame(width: 36, height: 36)
                        .background(Color.white)
                        .clipShape(Circle())
                        .shadow(color: AgentHubPalette.cardShadow, radius: 12, x: 0, y: 5)
                }
                .buttonStyle(.plain)

                VStack(alignment: .leading, spacing: 2) {
                    Text(viewModel.selectedSession.map(sessionTitle) ?? "选择 Session")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.text)
                        .lineLimit(1)
                    Text(selectedSessionContext)
                        .font(.system(size: 12))
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }

                Spacer()

                Menu {
                    Button {
                        prepareNewSession(projectID: viewModel.selectedSession?.projectId, profileID: viewModel.selectedSession?.profileId)
                    } label: {
                        Label("新建 Session", systemImage: "plus")
                    }

                    Divider()

                    ForEach(viewModel.projects.filter { proj in viewModel.sessions.contains { $0.projectId == proj.id } }) { project in
                        Section(project.name) {
                            ForEach(viewModel.sessions.filter { $0.projectId == project.id }.sorted(by: sortSessionsByUpdate)) { session in
                                Button(sessionTitle(session)) {
                                    openSession(session)
                                }
                            }
                        }
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.text)
                        .frame(width: 36, height: 36)
                        .background(Color.white)
                        .clipShape(Circle())
                        .shadow(color: AgentHubPalette.cardShadow, radius: 12, x: 0, y: 5)
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 14)

            AgentHubWorkspace(
                selectedAgentName: selectedAgentName,
                sessionAgent: viewModel.selectedSession?.agent ?? selectedAgentName,
                sessionCwd: viewModel.selectedSession?.cwd ?? "—",
                tasks: viewModel.selectedSessionTurns,
                selectedTaskID: viewModel.selectedTaskID,
                selectedDetail: selectedDetail,
                metricCounts: workspaceMetricCounts,
                text: $commandText,
                isSubmitting: viewModel.isSubmitting,
                onSelectTask: { taskID in
                    viewModel.selectTask(taskID)
                    Task { await viewModel.refreshTaskEvents(taskID: taskID) }
                },
                onSubmit: submitWorkspacePrompt,
                onApprove: { optionID, promptID, taskID in
                    Task {
                        await viewModel.approve(optionID: optionID, promptID: promptID, taskID: taskID)
                    }
                }
            )
        }
        .background(AgentHubPalette.background)
    }

    private var workspaceMetricCounts: WorkspaceMetricCounts {
        let turns = viewModel.selectedSessionTurns
        let active = turns.filter { $0.status == "running" || $0.status == "pending" }.count
        let approval = selectedDetail?.pendingPermissionCount ?? 0
        return WorkspaceMetricCounts(
            agents: viewModel.availableAgents.count,
            turns: turns.count,
            active: active,
            approval: approval
        )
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
                AgentHubTopBar(title: "项目", subtitle: "按 Project 和 Profile 浏览并打开会话") {
                    prepareNewSession(projectID: viewModel.selectedSessionDetail?.projectId ?? viewModel.projects.first?.id, profileID: nil)
                }

                AgentHubCard {
                    VStack(alignment: .leading, spacing: 12) {
                        HStack {
                            AgentHubSectionTitle("Profiles")
                            Spacer()
                            Button {
                                showingAddProfile = true
                            } label: {
                                Label("新建 Profile", systemImage: "plus")
                            }
                            .font(.caption.weight(.semibold))
                        }

                        if viewModel.profiles.isEmpty {
                            Text("暂无 Profile。Profile 会绑定 Agent 和 system prompt，用来快速创建会话。")
                                .font(.caption)
                                .foregroundStyle(AgentHubPalette.secondaryText)
                        } else {
                            ForEach(viewModel.profiles) { profile in
                                ProfileSessionGroup(
                                    profile: profile,
                                    sessions: sessions(forProfile: profile.id),
                                    selectedSessionID: viewModel.selectedSessionID,
                                    onEdit: { editingProfile = profile },
                                    onNewSession: { prepareNewSession(projectID: nil, profileID: profile.id) },
                                    onOpenSession: openSession,
                                    onDeleteSession: { session in Task { await viewModel.deleteSession(session.id) } }
                                )
                            }
                        }
                    }
                }

                AgentHubCard {
                    VStack(alignment: .leading, spacing: 12) {
                        HStack {
                            AgentHubSectionTitle("Projects")
                            Spacer()
                            Button {
                                newProjectName = ""
                                newProjectPath = viewModel.configuration.trimmedCWD
                                showingAddProject = true
                            } label: {
                                Image(systemName: "folder.badge.plus")
                            }
                            .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))
                        }

                        if viewModel.projects.isEmpty {
                            VStack(alignment: .leading, spacing: 8) {
                                Text("还没有 Project。Project 会把 Agent 的文件操作限制在指定目录内。")
                                    .font(.caption)
                                    .foregroundStyle(AgentHubPalette.secondaryText)
                                Button {
                                    newProjectName = ""
                                    newProjectPath = viewModel.configuration.trimmedCWD
                                    showingAddProject = true
                                } label: {
                                    Label("创建 Project", systemImage: "plus")
                                        .font(.caption.weight(.semibold))
                                        .foregroundStyle(AgentHubPalette.secondaryText)
                                }
                                .buttonStyle(.plain)
                            }
                        } else {
                            ForEach(viewModel.projects) { project in
                                ProjectSessionGroup(
                                    project: project,
                                    sessions: sessions(forProject: project.id),
                                    selectedSessionID: viewModel.selectedSessionID,
                                    onNewSession: { prepareNewSession(projectID: project.id, profileID: nil) },
                                    onOpenSession: openSession,
                                    onDeleteSession: { session in Task { await viewModel.deleteSession(session.id) } },
                                    onDeleteProject: { Task { await viewModel.deleteProject(project.id) } }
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
            await viewModel.refreshProfiles()
            await viewModel.refreshProjects()
            await viewModel.refreshSessions()
        }
        .sheet(isPresented: $showingAddProject) {
            ProjectEditorSheet(
                name: $newProjectName,
                path: $newProjectPath,
                browser: viewModel.fileBrowser,
                isSaving: viewModel.isCreatingProject,
                errorMessage: viewModel.lastErrorMessage
            ) {
                Task {
                    if await viewModel.createProject(name: newProjectName, path: newProjectPath) {
                        showingAddProject = false
                    }
                }
            } onBrowse: { path in
                Task { await viewModel.browse(path: path, dirsOnly: true) }
            }
            .presentationDetents([.large])
            .task {
                await viewModel.browse(path: newProjectPath.isEmpty ? nil : newProjectPath, dirsOnly: true)
            }
        }
    }

    private func sessions(forProfile profileID: String) -> [ACPSession] {
        viewModel.sessions
            .filter { $0.profileId == profileID }
            .sorted(by: sortSessionsByUpdate)
    }

    private func sessions(forProject projectID: String) -> [ACPSession] {
        viewModel.sessions
            .filter { $0.projectId == projectID && ($0.profileId ?? "").isEmpty }
            .sorted(by: sortSessionsByUpdate)
    }

    private func sortSessionsByUpdate(_ lhs: ACPSession, _ rhs: ACPSession) -> Bool {
        (lhs.updatedDate ?? .distantPast) > (rhs.updatedDate ?? .distantPast)
    }

    private func prepareNewSession(projectID: String?, profileID: String?) {
        guard viewModel.projects.isEmpty == false else {
            viewModel.lastErrorMessage = "请先创建 Project"
            return
        }
        let profile = profileID.flatMap { id in viewModel.profiles.first { $0.id == id } }
        sessionDraftProjectID = projectID ?? viewModel.selectedSessionDetail?.projectId ?? viewModel.projects.first?.id ?? ""
        sessionDraftProfileID = profileID ?? ""
        sessionDraftAgent = profile?.agentId ?? viewModel.configuration.selectedAgent
        if sessionDraftAgent.isEmpty {
            sessionDraftAgent = displayedAgents.first?.agentID ?? ""
        }
        sessionDraftTitle = ""
        showingAddSession = true
    }

    private func openSession(_ session: ACPSession) {
        Task {
            await viewModel.openSession(session.id)
            selectedAgentName = session.agent
            selectedPage = .terminal
        }
    }

    private var usagePage: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                AgentHubTopBar(title: "Token Usage", subtitle: "按 Codex、Claude Code、Gemini 查看本地 token 消耗") {
                    Task { await viewModel.syncTokenUsage() }
                }

                TokenUsagePanel(
                    overview: viewModel.tokenkitOverview,
                    isSyncing: viewModel.isSyncingTokenUsage,
                    selectedDays: viewModel.tokenUsageDays,
                    compact: false
                ) {
                    Task { await viewModel.syncTokenUsage() }
                } onDaysChange: { days in
                    Task { await viewModel.setTokenUsageDays(days) }
                }
            }
            .padding(20)
        }
        .refreshable {
            await viewModel.refreshTokenkitOverview()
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

    private var recentSessions: [ACPSession] {
        viewModel.sessions.sorted(by: sortSessionsByUpdate)
    }

    private var selectedSessionContext: String {
        guard let session = viewModel.selectedSession else {
            return "Project -> Session -> Turn"
        }
        let project = viewModel.projects.first { $0.id == session.projectId }?.name ?? session.cwd
        return "\(project) · \(session.agent)"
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

    private var tokensTotalLabel: String {
        let total = viewModel.tokenkitOverview?.totals.values.reduce(0) { $0 + $1.totalTokens } ?? 0
        if total >= 1_000_000 {
            return String(format: "%.1fM", Double(total) / 1_000_000)
        }
        if total >= 1_000 {
            return "\(total / 1_000)k"
        }
        return "\(total)"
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

private struct GatewayMetricsCard: View {
    let healthState: ACPHealthState
    let latency: String
    let version: String
    let connectionCount: Int
    let cwd: String

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 14) {
                HubCardHeader(
                    "ACP Gateway",
                    action: AnyView(HubHealthBadge(healthState))
                )
                HubMetricGrid(items: [
                    HubMetric(label: "延迟", value: latency),
                    HubMetric(label: "版本", value: version),
                    HubMetric(label: "连接数", value: "\(connectionCount)"),
                    HubMetric(label: "cwd", value: cwd, tint: AgentHubPalette.secondaryText),
                ])
            }
        }
    }
}

private struct TodayRunsCard: View {
    let sessions: [ACPSession]
    let tokensSummary: String

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 14) {
                HubCardHeader("今日运行")
                HubMetricGrid(items: [
                    HubMetric(label: "已完成", value: "\(completed)", tint: AgentHubPalette.green),
                    HubMetric(label: "运行中", value: "\(running)", tint: AgentHubPalette.blue),
                    HubMetric(label: "失败", value: "\(failed)", tint: Color(red: 0.85, green: 0.18, blue: 0.14)),
                    HubMetric(label: "tokens", value: tokensSummary, tint: AgentHubPalette.orange),
                ])
            }
        }
    }

    private var completed: Int { sessions.filter { $0.status == "completed" }.count }
    private var running: Int { sessions.filter { $0.status == "running" }.count }
    private var failed: Int { sessions.filter { $0.status == "failed" || $0.status == "cancelled" }.count }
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
                    InfoPair(label: "Turn 数", value: "\(taskCount)")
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
                HubIconTile(icon: agent.icon, tint: agent.color, size: 32)

                VStack(alignment: .leading, spacing: 2) {
                    Text(agent.name)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(agent.slug)
                        .font(.system(size: 12))
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }

                Spacer()

                HubStatusPill(label: agent.status, tone: hubStatusTone(agent.status))
            }
            .padding(.vertical, 6)
        }
        .buttonStyle(.plain)
    }
}

private func hubStatusTone(_ status: String) -> HubIconTone {
    switch status {
    case "运行中": return .green
    case "待命", "空闲中": return .blue
    case "未启动": return .gray
    default: return .gray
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

private struct ProfileSessionGroup: View {
    let profile: ACPProfile
    let sessions: [ACPSession]
    let selectedSessionID: String?
    let onEdit: () -> Void
    let onNewSession: () -> Void
    let onOpenSession: (ACPSession) -> Void
    let onDeleteSession: (ACPSession) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text((profile.icon?.isEmpty == false ? profile.icon : "🤖") ?? "🤖")
                VStack(alignment: .leading, spacing: 2) {
                    Text(profile.name)
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(profile.agentId)
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.secondaryText)
                }
                Spacer()
                Button(action: onNewSession) {
                    Image(systemName: "plus")
                }
                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))
                Button(action: onEdit) {
                    Image(systemName: "pencil")
                }
                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.gray))
            }

            if sessions.isEmpty {
                Button(action: onNewSession) {
                    Label("New session", systemImage: "plus")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.secondaryText)
                }
                .buttonStyle(.plain)
                .padding(.leading, 28)
            } else {
                ForEach(sessions) { session in
                    WebSessionRow(
                        session: session,
                        isSelected: session.id == selectedSessionID,
                        showsAgent: false,
                        onOpen: { onOpenSession(session) },
                        onDelete: { onDeleteSession(session) }
                    )
                }
                Button(action: onNewSession) {
                    Label("New session", systemImage: "plus")
                        .font(.caption.weight(.semibold))
                }
                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))
                .padding(.leading, 28)
            }
        }
        .padding(.vertical, 8)
    }
}

private struct ProjectSessionGroup: View {
    let project: ACPProject
    let sessions: [ACPSession]
    let selectedSessionID: String?
    let onNewSession: () -> Void
    let onOpenSession: (ACPSession) -> Void
    let onDeleteSession: (ACPSession) -> Void
    let onDeleteProject: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: "folder")
                    .foregroundStyle(AgentHubPalette.blue)
                VStack(alignment: .leading, spacing: 2) {
                    Text(project.name)
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(project.path)
                        .font(.caption2)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(1)
                }
                Spacer()
                Text("\(sessions.count)")
                    .font(.caption.weight(.bold))
                    .foregroundStyle(AgentHubPalette.secondaryText)
                Button(action: onNewSession) {
                    Image(systemName: "plus")
                }
                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))
                Button(role: .destructive, action: onDeleteProject) {
                    Image(systemName: "trash")
                }
                .buttonStyle(AgentHubMiniButtonStyle(tint: .red))
            }

            if sessions.isEmpty {
                Button(action: onNewSession) {
                    Label("New session", systemImage: "plus")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.secondaryText)
                }
                .buttonStyle(.plain)
                .padding(.leading, 28)
            } else {
                ForEach(sessions) { session in
                    WebSessionRow(
                        session: session,
                        isSelected: session.id == selectedSessionID,
                        showsAgent: true,
                        onOpen: { onOpenSession(session) },
                        onDelete: { onDeleteSession(session) }
                    )
                }
            }
        }
        .padding(.vertical, 8)
    }
}

private struct WebSessionRow: View {
    let session: ACPSession
    let isSelected: Bool
    let showsAgent: Bool
    let onOpen: () -> Void
    let onDelete: () -> Void

    var body: some View {
        Button(action: onOpen) {
            HStack(spacing: 8) {
                Circle()
                    .fill(statusColor)
                    .frame(width: 8, height: 8)
                Text(sessionTitle(session))
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(isSelected ? Color.white : AgentHubPalette.text)
                    .lineLimit(1)
                Spacer()
                if showsAgent {
                    Text(session.agent)
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(isSelected ? Color.white.opacity(0.8) : AgentHubPalette.secondaryText)
                }
                Button(role: .destructive, action: onDelete) {
                    Image(systemName: "xmark")
                        .font(.caption2.weight(.bold))
                }
                .buttonStyle(.plain)
                .foregroundStyle(isSelected ? Color.white.opacity(0.8) : AgentHubPalette.secondaryText)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(isSelected ? AgentHubPalette.blue : Color.black.opacity(0.035))
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .padding(.leading, 22)
        }
        .buttonStyle(.plain)
    }

    private var statusColor: Color {
        switch session.status {
        case "running": return AgentHubPalette.blue
        case "idle": return AgentHubPalette.green
        case "cancelled": return .red
        default: return AgentHubPalette.gray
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
                    Text(sessionTitle(session))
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

struct WorkspaceMetricCounts: Equatable {
    let agents: Int
    let turns: Int
    let active: Int
    let approval: Int
}

private struct AgentHubWorkspace: View {
    let selectedAgentName: String
    let sessionAgent: String
    let sessionCwd: String
    let tasks: [ACPTask]
    let selectedTaskID: String?
    let selectedDetail: ACPTaskDetailState?
    let metricCounts: WorkspaceMetricCounts
    @Binding var text: String
    let isSubmitting: Bool
    let onSelectTask: (String) -> Void
    let onSubmit: () -> Void
    let onApprove: (String, String, String) -> Void

    @FocusState private var inputFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    contextRow

                    if tasks.isEmpty == false {
                        turnsRail
                    }

                    conversationStream
                }
                .padding(.horizontal, 20)
                .padding(.top, 4)
                .padding(.bottom, 20)
            }

            composer
        }
    }

    private var contextRow: some View {
        HStack(spacing: 8) {
            HubIconTile(icon: "terminal", tone: .blue, size: 28)
            VStack(alignment: .leading, spacing: 2) {
                Text("\(sessionAgent) @ \(sessionCwd)")
                    .font(.system(size: 13, weight: .semibold, design: .monospaced))
                    .foregroundStyle(AgentHubPalette.text)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Text(contextSubtitle)
                    .font(.system(size: 11))
                    .foregroundStyle(AgentHubPalette.secondaryText)
            }
            Spacer()
            if metricCounts.approval > 0 {
                HubStatusPill(label: "审批 \(metricCounts.approval)", tone: .orange)
            } else if metricCounts.active > 0 {
                HubStatusPill(label: "运行中 \(metricCounts.active)", tone: .blue)
            }
        }
    }

    private var contextSubtitle: String {
        var parts: [String] = []
        parts.append("\(metricCounts.turns) turns")
        if metricCounts.active > 0 {
            parts.append("\(metricCounts.active) active")
        }
        return parts.joined(separator: " · ")
    }

    private var turnsRail: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(tasks.prefix(12)) { task in
                    Button {
                        onSelectTask(task.id)
                    } label: {
                        let selected = task.id == selectedTaskID
                        HStack(spacing: 7) {
                            Circle()
                                .fill(hubTurnStatusColor(task.status))
                                .frame(width: 7, height: 7)
                            Text(String(task.id.prefix(8)))
                                .font(.system(size: 12, weight: .semibold, design: .monospaced))
                                .foregroundStyle(selected ? Color.white : AgentHubPalette.text)
                            Text(task.status.localizedTurnStatus)
                                .font(.system(size: 11))
                                .foregroundStyle(selected ? Color.white.opacity(0.78) : AgentHubPalette.secondaryText)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(selected ? AgentHubPalette.blue : AgentHubPalette.card)
                        .clipShape(Capsule())
                        .shadow(color: AgentHubPalette.cardShadow, radius: 8, x: 0, y: 3)
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    @ViewBuilder
    private var conversationStream: some View {
        if let detail = selectedDetail {
            HubMessageCard(
                kind: .prompt,
                title: "Prompt",
                subtitle: "you · \(detail.task.agent)",
                message: detail.task.prompt
            )

            if detail.thinkingText.isEmpty == false {
                HubReasoningCard(text: detail.thinkingText)
            }

            if detail.resultText.isEmpty == false {
                HubMessageCard(
                    kind: detail.task.status == "failed" ? .error : .answer,
                    title: detail.task.status == "failed" ? "Error" : "Assistant",
                    subtitle: detail.task.agent,
                    message: detail.resultText
                )
            } else if detail.eventLog.isEmpty && detail.thinkingText.isEmpty {
                HubStatusCard(summary: detail.statusSummary, status: detail.task.status)
            }

            let pendingPermissions = detail.permissionPrompts.filter { $0.submittedOptionID == nil }
            ForEach(pendingPermissions) { permission in
                PermissionCard(
                    permission: permission,
                    taskID: detail.task.id,
                    onApprove: onApprove
                )
            }

            if detail.task.cwd.isEmpty == false || detail.eventLog.isEmpty == false {
                HubToolsCard(cwd: detail.task.cwd, lastEvent: detail.eventLog.last?.title)
            }
        } else {
            HubEmptyState()
        }
    }

    private var composer: some View {
        HStack(alignment: .bottom, spacing: 10) {
            TextField("让 \(selectedAgentName) 做什么…", text: $text, axis: .vertical)
                .lineLimit(1...4)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .font(.system(size: 14))
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .background(Color.white)
                .clipShape(RoundedRectangle(cornerRadius: 18, style: .continuous))
                .shadow(color: AgentHubPalette.cardShadow, radius: 8, x: 0, y: 3)
                .focused($inputFocused)
                .onSubmit(onSubmit)

            Button(action: onSubmit) {
                Group {
                    if isSubmitting {
                        ProgressView()
                            .controlSize(.small)
                            .tint(.white)
                    } else {
                        Image(systemName: "paperplane.fill")
                            .font(.system(size: 16, weight: .semibold))
                    }
                }
                .foregroundStyle(.white)
                .frame(width: 44, height: 44)
                .background(submitDisabled ? AgentHubPalette.gray : AgentHubPalette.blue)
                .clipShape(Circle())
            }
            .buttonStyle(.plain)
            .disabled(submitDisabled)
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 14)
        .background(AgentHubPalette.background)
        .overlay(alignment: .top) {
            Rectangle().fill(AgentHubPalette.divider).frame(height: 1)
        }
    }

    private var submitDisabled: Bool {
        isSubmitting || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
}

private enum HubMessageKind {
    case prompt
    case answer
    case error

    var tone: Color {
        switch self {
        case .prompt: return AgentHubPalette.blue
        case .answer: return AgentHubPalette.green
        case .error: return Color(red: 0.85, green: 0.18, blue: 0.14)
        }
    }

    var icon: String {
        switch self {
        case .prompt: return "person.crop.circle.fill"
        case .answer: return "sparkles"
        case .error: return "xmark.octagon.fill"
        }
    }
}

private struct HubMessageCard: View {
    let kind: HubMessageKind
    let title: String
    let subtitle: String
    let message: String

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 10) {
                    Image(systemName: kind.icon)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(kind.tone)
                        .frame(width: 28, height: 28)
                        .background(kind.tone.opacity(0.14))
                        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    VStack(alignment: .leading, spacing: 1) {
                        Text(title)
                            .font(.system(size: 14, weight: .bold))
                            .foregroundStyle(AgentHubPalette.text)
                        Text(subtitle)
                            .font(.system(size: 12))
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }
                    Spacer()
                }

                Text(message)
                    .font(.system(size: 14))
                    .foregroundStyle(AgentHubPalette.text)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
        }
    }
}

private struct HubReasoningCard: View {
    let text: String

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "brain")
                .font(.system(size: 13, weight: .semibold))
                .foregroundStyle(AgentHubPalette.orange)
                .frame(width: 28, height: 28)
                .background(AgentHubPalette.orange.opacity(0.14))
                .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            VStack(alignment: .leading, spacing: 4) {
                Text("Reasoning")
                    .font(.system(size: 12, weight: .bold))
                    .foregroundStyle(AgentHubPalette.text)
                Text(text)
                    .font(.system(size: 13))
                    .foregroundStyle(AgentHubPalette.secondaryText)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AgentHubPalette.orange.opacity(0.08))
        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
    }
}

private struct HubStatusCard: View {
    let summary: String
    let status: String

    var body: some View {
        AgentHubCard {
            HStack(spacing: 10) {
                ProgressView()
                    .controlSize(.small)
                VStack(alignment: .leading, spacing: 2) {
                    Text(summary)
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(status.localizedTurnStatus)
                        .font(.system(size: 12))
                        .foregroundStyle(AgentHubPalette.secondaryText)
                }
                Spacer()
            }
        }
    }
}

private struct HubToolsCard: View {
    let cwd: String
    let lastEvent: String?

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 10) {
                Text("Tools")
                    .font(.system(size: 14, weight: .bold))
                    .foregroundStyle(AgentHubPalette.text)
                metricRow(label: "cwd", value: cwd.isEmpty ? "—" : cwd)
                if let lastEvent {
                    Divider().padding(.leading, 0)
                    metricRow(label: "last", value: lastEvent)
                }
            }
        }
    }

    @ViewBuilder
    private func metricRow(label: String, value: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Text(label)
                .font(.system(size: 11, weight: .semibold))
                .tracking(0.66)
                .textCase(.uppercase)
                .foregroundStyle(AgentHubPalette.secondaryText)
                .frame(width: 50, alignment: .leading)
            Text(value)
                .font(.system(size: 13, design: .monospaced))
                .foregroundStyle(AgentHubPalette.text)
                .frame(maxWidth: .infinity, alignment: .leading)
                .lineLimit(2)
        }
    }
}

private struct HubEmptyState: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HubIconTile(icon: "bubble.left.and.bubble.right", tone: .blue, size: 36)
            Text("选择一个 Turn，或在当前 Session 里发送下一条消息。")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(AgentHubPalette.text)
            Text("这里会显示 Agent 的流式输出、思考过程、结果和权限确认。")
                .font(.system(size: 12))
                .foregroundStyle(AgentHubPalette.secondaryText)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(20)
        .background(Color.white)
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        .shadow(color: AgentHubPalette.cardShadow, radius: 12, x: 0, y: 5)
    }
}

private func hubTurnStatusColor(_ status: String) -> Color {
    switch status {
    case "completed": return AgentHubPalette.green
    case "failed", "cancelled": return Color(red: 0.85, green: 0.18, blue: 0.14)
    case "running": return AgentHubPalette.blue
    case "pending": return AgentHubPalette.orange
    default: return AgentHubPalette.gray
    }
}

private extension String {
    var localizedTurnStatus: String {
        switch self {
        case "pending": return "待执行"
        case "running": return "运行中"
        case "completed": return "已完成"
        case "failed": return "失败"
        case "cancelled": return "已取消"
        default: return self
        }
    }
}

private struct PermissionCard: View {
    let permission: ACPPermissionState
    let taskID: String
    let onApprove: (String, String, String) -> Void

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 10) {
                    Image(systemName: "hand.raised.fill")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.orange)
                        .frame(width: 28, height: 28)
                        .background(AgentHubPalette.orange.opacity(0.14))
                        .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    VStack(alignment: .leading, spacing: 1) {
                        Text("权限确认")
                            .font(.system(size: 14, weight: .bold))
                            .foregroundStyle(AgentHubPalette.text)
                        Text("Agent 需要你确认一次工具操作")
                            .font(.system(size: 12))
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }
                    Spacer()
                }

                Text(permission.prompt.title)
                    .font(.system(size: 13, design: .monospaced))
                    .foregroundStyle(AgentHubPalette.text)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .background(Color(red: 0.949, green: 0.957, blue: 0.973))
                    .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    .fixedSize(horizontal: false, vertical: true)

                HStack(spacing: 8) {
                    ForEach(permission.prompt.options) { option in
                        let isReject = option.kind.hasPrefix("reject")
                        let isPrimary = option.kind.hasPrefix("allow")
                        Button {
                            onApprove(option.optionId, permission.id, taskID)
                        } label: {
                            Text(option.name)
                                .font(.system(size: 13, weight: .semibold))
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(AgentHubActionButtonStyle(
                            tint: isReject ? Color(red: 0.85, green: 0.18, blue: 0.14) : AgentHubPalette.blue,
                            filled: isPrimary
                        ))
                        .disabled(permission.isSubmitting || permission.submittedOptionID != nil)
                    }
                }

                if let submitted = permission.submittedOptionID {
                    Label("已提交: \(submitted)", systemImage: "checkmark.circle.fill")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(AgentHubPalette.green)
                }

                if let error = permission.errorMessage {
                    Label(error, systemImage: "exclamationmark.triangle.fill")
                        .font(.system(size: 12))
                        .foregroundStyle(Color(red: 0.85, green: 0.18, blue: 0.14))
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}


private struct TokenUsagePanel: View {
    let overview: ACPTokenkitOverview?
    let isSyncing: Bool
    let selectedDays: Int
    let compact: Bool
    let onSync: () -> Void
    let onDaysChange: (Int) -> Void

    private let apps = ["codex", "claude-code", "gemini"]
    private let windows = [7, 30]

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Token Usage")
                        .font(.headline.weight(.bold))
                        .foregroundStyle(AgentHubPalette.text)
                    Text(statusText)
                        .font(.caption)
                        .foregroundStyle(AgentHubPalette.secondaryText)
                        .lineLimit(2)
                }
                Spacer()
                Button(action: onSync) {
                    Label(isSyncing ? "Syncing" : "Sync", systemImage: isSyncing ? "arrow.triangle.2.circlepath" : "arrow.clockwise")
                        .font(.caption.weight(.semibold))
                }
                .disabled(isSyncing)
                .buttonStyle(.bordered)
            }

            Picker("Range", selection: selectedDaysBinding) {
                ForEach(windows, id: \.self) { days in
                    Text("\(days)天").tag(days)
                }
            }
            .pickerStyle(.segmented)

            if let overview {
                VStack(spacing: 10) {
                    ForEach(apps, id: \.self) { app in
                        TokenAppSummaryCard(app: app, summary: overview.totals[app])
                    }
                }

                VStack(alignment: .leading, spacing: 10) {
                    Text("最近 \(selectedDays) 天")
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(AgentHubPalette.text)

                    ForEach(Array(dailyRows(from: overview.timeline).prefix(compact ? 5 : selectedDays))) { day in
                        TokenDailyCard(day: day, apps: apps)
                    }
                }
            } else {
                AgentHubCard {
                    VStack(alignment: .leading, spacing: 10) {
                        Image(systemName: "chart.bar.doc.horizontal")
                            .font(.title2)
                            .foregroundStyle(AgentHubPalette.blue)
                        Text("还没有用量数据")
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                        Text("连接 acp-gateway 后点击 Sync，读取本地 Codex、Claude Code 和 Gemini token 统计。")
                            .font(.caption)
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }
                }
            }
        }
        .padding(compact ? 14 : 0)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(compact ? AgentHubPalette.background : Color.clear)
    }

    private var selectedDaysBinding: Binding<Int> {
        Binding(
            get: { selectedDays },
            set: { onDaysChange($0) }
        )
    }

    private var statusText: String {
        guard let sync = overview?.sync else { return "未同步" }
        if isSyncing || sync.running { return "正在同步本地 usage logs" }
        if let error = sync.lastError, error.isEmpty == false { return "同步失败: \(error)" }
        if let finished = sync.lastFinishedAt, finished.isEmpty == false { return "最近同步 \(relativeTime(finished))" }
        return sync.enabled ? "等待后台同步" : "后台同步关闭"
    }

    private func dailyRows(from buckets: [ACPTokenTimeBucket]) -> [TokenDailyUsage] {
        var index: [String: TokenDailyUsage] = [:]
        for bucket in buckets {
            var day = index[bucket.localDate] ?? TokenDailyUsage(localDate: bucket.localDate)
            let app = bucket.app ?? "unknown"
            day.apps[app, default: .empty].accumulate(bucket)
            day.total += bucket.totalTokens
            index[bucket.localDate] = day
        }
        return index.values.sorted { $0.localDate > $1.localDate }
    }
}

private struct TokenAppSummaryCard: View {
    let app: String
    let summary: ACPTokenUsageSummary?

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 10) {
                    Image(systemName: icon)
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(tint)
                        .frame(width: 24, height: 24)
                        .background(tint.opacity(0.12))
                        .clipShape(RoundedRectangle(cornerRadius: 6, style: .continuous))

                    VStack(alignment: .leading, spacing: 2) {
                        Text(appDisplayName(app))
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(AgentHubPalette.text)
                        Text("\(summary?.records ?? 0) records")
                            .font(.caption2)
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }

                    Spacer()

                    Text(formatTokens(summary?.totalTokens ?? 0))
                        .font(.subheadline.monospacedDigit().weight(.bold))
                        .foregroundStyle(tint)
                }

                TokenMetricGrid(row: TokenUsageNumbers(summary: summary))
            }
        }
    }

    private var icon: String {
        switch app {
        case "codex": return "hexagon"
        case "claude-code": return "diamond"
        case "gemini": return "sparkle"
        default: return "circle"
        }
    }

    private var tint: Color {
        switch app {
        case "codex": return AgentHubPalette.blue
        case "claude-code": return AgentHubPalette.orange
        case "gemini": return AgentHubPalette.green
        default: return AgentHubPalette.gray
        }
    }
}

private struct TokenDailyCard: View {
    let day: TokenDailyUsage
    let apps: [String]

    var body: some View {
        AgentHubCard {
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    Text(day.localDate)
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(AgentHubPalette.text)
                    Spacer()
                    Text(formatTokens(day.total))
                        .font(.subheadline.monospacedDigit().weight(.bold))
                        .foregroundStyle(AgentHubPalette.blue)
                }

                Grid(alignment: .trailing, horizontalSpacing: 10, verticalSpacing: 5) {
                    GridRow {
                        Text("")
                        ForEach(apps, id: \.self) { app in
                            Text(shortAppName(app))
                                .font(.caption2.weight(.bold))
                                .foregroundStyle(AgentHubPalette.secondaryText)
                        }
                    }

                    ForEach(TokenUsageMetric.allCases) { metric in
                        GridRow {
                            Text(metric.title)
                                .font(.caption2)
                                .foregroundStyle(AgentHubPalette.secondaryText)
                                .frame(maxWidth: .infinity, alignment: .leading)

                            ForEach(apps, id: \.self) { app in
                                let value = day.apps[app]?.value(for: metric) ?? 0
                                Text(formatTokens(value))
                                    .font(.caption2.monospacedDigit().weight(metric == .total ? .bold : .regular))
                                    .foregroundStyle(metric == .total ? AgentHubPalette.text : AgentHubPalette.secondaryText)
                            }
                        }
                    }
                }
            }
        }
    }
}

private struct TokenMetricGrid: View {
    let row: TokenUsageNumbers

    var body: some View {
        Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 6) {
            GridRow {
                metric("in", row.input)
                metric("out", row.output)
                metric("cache", row.cache)
            }
            GridRow {
                metric("reason", row.reasoning)
                metric("tool", row.tool)
                metric("total", row.total, emphasized: true)
            }
        }
    }

    private func metric(_ title: String, _ value: Int, emphasized: Bool = false) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.caption2)
                .foregroundStyle(AgentHubPalette.secondaryText)
            Text(formatTokens(value))
                .font(.caption.monospacedDigit().weight(emphasized ? .bold : .semibold))
                .foregroundStyle(emphasized ? AgentHubPalette.text : AgentHubPalette.secondaryText)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

private enum TokenUsageMetric: String, CaseIterable, Identifiable {
    case input
    case output
    case cache
    case reasoning
    case tool
    case total

    var id: String { rawValue }

    var title: String {
        switch self {
        case .input: return "in"
        case .output: return "out"
        case .cache: return "cache"
        case .reasoning: return "reason"
        case .tool: return "tool"
        case .total: return "total"
        }
    }
}

private struct TokenDailyUsage: Identifiable {
    let localDate: String
    var total = 0
    var apps: [String: TokenUsageNumbers] = [:]

    var id: String { localDate }
}

private struct TokenUsageNumbers {
    var input = 0
    var output = 0
    var cache = 0
    var reasoning = 0
    var tool = 0
    var total = 0

    static let empty = TokenUsageNumbers()

    init() {}

    init(summary: ACPTokenUsageSummary?) {
        input = summary?.inputTokens ?? 0
        output = summary?.outputTokens ?? 0
        cache = summary?.cachedInputTokens ?? 0
        reasoning = summary?.reasoningTokens ?? 0
        tool = summary?.toolTokens ?? 0
        total = summary?.totalTokens ?? 0
    }

    mutating func accumulate(_ bucket: ACPTokenTimeBucket) {
        input += bucket.inputTokens
        output += bucket.outputTokens
        cache += bucket.cachedInputTokens
        reasoning += bucket.reasoningTokens
        tool += bucket.toolTokens
        total += bucket.totalTokens
    }

    func value(for metric: TokenUsageMetric) -> Int {
        switch metric {
        case .input: return input
        case .output: return output
        case .cache: return cache
        case .reasoning: return reasoning
        case .tool: return tool
        case .total: return total
        }
    }
}

private func appDisplayName(_ app: String) -> String {
    switch app {
    case "codex": return "Codex"
    case "claude-code": return "Claude Code"
    case "gemini": return "Gemini"
    default: return app
    }
}

private func sessionTitle(_ session: ACPSession) -> String {
    let title = session.title?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    return title.isEmpty ? session.id : title
}

private func shortAppName(_ app: String) -> String {
    switch app {
    case "claude-code": return "Claude"
    default: return appDisplayName(app)
    }
}

private func formatTokens(_ value: Int) -> String {
    if value <= 0 { return "—" }
    if value >= 1_000_000 {
        return String(format: "%.1fM", Double(value) / 1_000_000)
    }
    if value >= 1_000 {
        return String(format: "%.1fK", Double(value) / 1_000)
    }
    return "\(value)"
}

private func relativeTime(_ raw: String) -> String {
    guard let date = ACPDateParser.parse(raw) else { return raw }
    return date.formatted(.relative(presentation: .named))
}

private struct AgentHubBottomBar: View {
    @Binding var selectedPage: AgentHubPage

    private let pages: [AgentHubPage] = [.overview, .terminal, .projects, .usage, .vnc, .settings]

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

    private let pages: [AgentHubPage] = [.overview, .terminal, .projects, .usage, .vnc, .settings]

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            VStack(alignment: .leading, spacing: 6) {
                MirageWordmark()
            }
            .padding(.top, 20)
            .padding(.leading, 14)

            VStack(spacing: 6) {
                ForEach(pages) { page in
                    Button {
                        selectedPage = page
                    } label: {
                        Label(page.title, systemImage: page.icon)
                            .font(.system(size: 14, weight: selectedPage == page ? .semibold : .medium))
                            .foregroundStyle(selectedPage == page ? AgentHubPalette.blue : AgentHubPalette.text)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 7)
                            .background(selectedPage == page ? AgentHubPalette.blue.opacity(0.10) : Color.clear)
                            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 14)

            Spacer()

            AgentHubCard {
                VStack(alignment: .leading, spacing: 8) {
                    Label("ACP Gateway", systemImage: "server.rack")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(AgentHubPalette.text)
                    HStack {
                        HubHealthBadge(healthState)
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
        .background(AgentHubPalette.card)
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

private struct ProfileEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    let profile: ACPProfile?
    let agents: [AgentHubAgent]
    let onSave: (ACPProfileRequest) -> Void
    var onDelete: (() -> Void)?

    @State private var icon: String
    @State private var name: String
    @State private var agentID: String
    @State private var description: String
    @State private var systemPrompt: String

    init(profile: ACPProfile?, agents: [AgentHubAgent], onSave: @escaping (ACPProfileRequest) -> Void, onDelete: (() -> Void)? = nil) {
        self.profile = profile
        self.agents = agents
        self.onSave = onSave
        self.onDelete = onDelete
        _icon = State(initialValue: profile?.icon ?? "")
        _name = State(initialValue: profile?.name ?? "")
        _agentID = State(initialValue: profile?.agentId ?? agents.first?.agentID ?? "")
        _description = State(initialValue: profile?.description ?? "")
        _systemPrompt = State(initialValue: profile?.systemPrompt ?? "")
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Profile") {
                    TextField("Icon", text: $icon)
                    TextField("Name", text: $name)
                    Picker("Agent", selection: $agentID) {
                        ForEach(agents) { agent in
                            Text(agent.name).tag(agent.agentID)
                        }
                    }
                    TextField("Description", text: $description)
                }

                Section("System Prompt") {
                    TextEditor(text: $systemPrompt)
                        .frame(minHeight: 180)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }

                if let onDelete {
                    Section {
                        Button("删除 Profile", role: .destructive, action: onDelete)
                    }
                }
            }
            .navigationTitle(profile == nil ? "New Profile" : "Edit Profile")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(profile == nil ? "创建" : "保存") {
                        onSave(
                            ACPProfileRequest(
                                name: name.trimmingCharacters(in: .whitespacesAndNewlines),
                                agentId: agentID,
                                systemPrompt: systemPrompt,
                                description: description.trimmingCharacters(in: .whitespacesAndNewlines),
                                icon: icon.trimmingCharacters(in: .whitespacesAndNewlines)
                            )
                        )
                    }
                    .disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || agentID.isEmpty)
                }
            }
        }
    }
}

private struct SessionEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    let projects: [ACPProject]
    let profiles: [ACPProfile]
    let agents: [AgentHubAgent]
    @Binding var projectID: String
    @Binding var profileID: String
    @Binding var agentID: String
    @Binding var title: String
    let onCreate: () -> Void

    private var selectedProfile: ACPProfile? {
        profiles.first { $0.id == profileID }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Session") {
                    Picker("Project", selection: $projectID) {
                        ForEach(projects) { project in
                            Text(project.name).tag(project.id)
                        }
                    }
                    Picker("Profile", selection: $profileID) {
                        Text("No profile").tag("")
                        ForEach(profiles) { profile in
                            Text("\(profile.icon ?? "🤖") \(profile.name)").tag(profile.id)
                        }
                    }
                    Picker("Agent", selection: $agentID) {
                        ForEach(agents) { agent in
                            Text(agent.name).tag(agent.agentID)
                        }
                    }
                    .disabled(selectedProfile != nil)
                    TextField("Title", text: $title)
                }

                if let selectedProfile {
                    Section("Profile Prompt") {
                        Text(selectedProfile.systemPrompt.isEmpty ? "(empty)" : selectedProfile.systemPrompt)
                            .font(.caption)
                            .foregroundStyle(AgentHubPalette.secondaryText)
                    }
                }
            }
            .onChange(of: profileID) { _, newValue in
                if let profile = profiles.first(where: { $0.id == newValue }) {
                    agentID = profile.agentId
                }
            }
            .navigationTitle("New Session")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("创建", action: onCreate)
                        .disabled(projectID.isEmpty || (selectedProfile == nil && agentID.isEmpty))
                }
            }
        }
    }
}

private struct ProjectEditorSheet: View {
    @Environment(\.dismiss) private var dismiss
    @Binding var name: String
    @Binding var path: String
    let browser: ACPFilesResponse?
    let isSaving: Bool
    let errorMessage: String?
    let onSave: () -> Void
    let onBrowse: (String?) -> Void

    private var trimmedPath: String {
        path.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    AgentHubCard {
                        VStack(alignment: .leading, spacing: 12) {
                            Text("Project")
                                .font(.headline.weight(.bold))
                                .foregroundStyle(AgentHubPalette.text)

                            TextField("名称，留空会从路径生成", text: $name)
                                .textFieldStyle(.roundedBorder)

                            TextField("/Users/me/Code/my-app", text: $path)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                                .textFieldStyle(.roundedBorder)

                            HStack(spacing: 8) {
                                Button {
                                    onBrowse(trimmedPath.isEmpty ? nil : trimmedPath)
                                } label: {
                                    Label("打开路径", systemImage: "folder")
                                }
                                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))

                                Button {
                                    path = browser?.path ?? path
                                    if name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                        name = projectName(from: path)
                                    }
                                } label: {
                                    Label("使用当前目录", systemImage: "checkmark.circle")
                                }
                                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.green))
                                .disabled(browser?.path == nil)
                            }
                        }
                    }

                    if let errorMessage, errorMessage.isEmpty == false {
                        Text(errorMessage)
                            .font(.caption)
                            .foregroundStyle(.red)
                            .padding(.horizontal, 4)
                    }

                    AgentHubCard {
                        VStack(alignment: .leading, spacing: 10) {
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("远程目录")
                                        .font(.headline.weight(.bold))
                                        .foregroundStyle(AgentHubPalette.text)
                                    Text(browser?.path ?? "选择一个目录作为 Project 根目录")
                                        .font(.caption)
                                        .foregroundStyle(AgentHubPalette.secondaryText)
                                        .lineLimit(1)
                                }
                                Spacer()
                                Button {
                                    onBrowse(nil)
                                } label: {
                                    Image(systemName: "house")
                                }
                                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.gray))
                            }

                            if let parent = browser?.parent, parent.isEmpty == false {
                                Button {
                                    onBrowse(parent)
                                } label: {
                                    Label("上一级", systemImage: "arrow.up")
                                }
                                .buttonStyle(AgentHubMiniButtonStyle(tint: AgentHubPalette.blue))
                            }

                            if let browser {
                                ForEach(browser.files.filter(\.isDir).prefix(40)) { file in
                                    Button {
                                        path = file.path
                                        if name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                            name = projectName(from: file.path)
                                        }
                                        onBrowse(file.path)
                                    } label: {
                                        HStack(spacing: 10) {
                                            Image(systemName: path == file.path ? "checkmark.circle.fill" : "folder")
                                                .foregroundStyle(path == file.path ? AgentHubPalette.green : AgentHubPalette.blue)
                                                .frame(width: 22)
                                            VStack(alignment: .leading, spacing: 2) {
                                                Text(file.name)
                                                    .font(.subheadline.weight(.semibold))
                                                    .foregroundStyle(AgentHubPalette.text)
                                                Text(file.path)
                                                    .font(.caption2)
                                                    .foregroundStyle(AgentHubPalette.secondaryText)
                                                    .lineLimit(1)
                                            }
                                            Spacer()
                                            Image(systemName: "chevron.right")
                                                .font(.caption.weight(.bold))
                                                .foregroundStyle(AgentHubPalette.secondaryText)
                                        }
                                        .padding(.vertical, 6)
                                    }
                                    .buttonStyle(.plain)
                                }
                            } else {
                                ProgressView()
                                    .frame(maxWidth: .infinity, alignment: .center)
                                    .padding(.vertical, 20)
                            }
                        }
                    }
                }
                .padding(20)
            }
            .navigationTitle("创建 Project")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                        .disabled(isSaving)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button {
                        if name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                            name = projectName(from: path)
                        }
                        onSave()
                    } label: {
                        if isSaving {
                            ProgressView()
                        } else {
                            Text("创建")
                        }
                    }
                    .disabled(trimmedPath.isEmpty || isSaving)
                }
            }
        }
    }

    private func projectName(from rawPath: String) -> String {
        let trimmed = rawPath.trimmingCharacters(in: .whitespacesAndNewlines)
        let last = URL(fileURLWithPath: trimmed).lastPathComponent
        return last.isEmpty ? "Home" : last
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
