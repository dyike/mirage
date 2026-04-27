import SwiftUI

struct ACPHeaderSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 14) {
                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 8) {
                        Text("MIRAGE")
                            .font(ACPFont.mono(18, weight: .bold))
                            .tracking(2.2)
                            .foregroundStyle(ACPTheme.accent)
                        Text("// local agents")
                            .font(ACPFont.mono(11, weight: .medium))
                            .foregroundStyle(ACPTheme.softText)
                    }

                    Text("家里的 Agent 控制台")
                        .font(ACPFont.mono(15, weight: .semibold))
                        .foregroundStyle(ACPTheme.text)
                        .lineLimit(2)

                    Text("把家里的各种 agent 收进一个顺手的移动 TUI：同步、下发任务、查看进度、处理审批。")
                        .font(ACPFont.mono(11))
                        .foregroundStyle(ACPTheme.mutedText)
                        .fixedSize(horizontal: false, vertical: true)
                }

                Spacer(minLength: 10)
                ACPHealthBadge(state: viewModel.healthState)
            }
            .padding(.horizontal, 20)
            .padding(.top, 20)
            .padding(.bottom, 14)

            ACPHeroCommandLine(viewModel: viewModel)
                .padding(.horizontal, 20)
                .padding(.bottom, 12)

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ACPMetricPill(label: "agents", value: "\(viewModel.availableAgents.count)", tint: ACPTheme.good)
                    ACPMetricPill(label: "tasks", value: "\(viewModel.tasks.count)", tint: ACPTheme.accent)
                    ACPMetricPill(label: "active", value: "\(activeTaskCount)", tint: ACPTheme.cyan)
                    ACPMetricPill(label: "approval", value: "\(approvalCount)", tint: ACPTheme.warn)
                }
                .padding(.horizontal, 20)
                .padding(.bottom, 16)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.panel.opacity(0.38))
        .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
    }

    private var activeTaskCount: Int {
        viewModel.tasks.filter { $0.status == "pending" || $0.status == "running" }.count
    }

    private var approvalCount: Int {
        viewModel.tasks.reduce(into: 0) { result, task in
            result += viewModel.detail(for: task).pendingPermissionCount
        }
    }
}

private struct ACPHeroCommandLine: View {
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        HStack(spacing: 9) {
            Text(">")
                .font(ACPFont.mono(13, weight: .bold))
                .foregroundStyle(ACPTheme.accent)
            Text(commandText)
                .font(ACPFont.mono(12, weight: .medium))
                .foregroundStyle(ACPTheme.text)
                .lineLimit(1)
            Spacer(minLength: 8)
            Circle()
                .fill(ACPTheme.accentSoft)
                .frame(width: 8, height: 8)
                .shadow(color: ACPTheme.accentSoft.opacity(0.8), radius: 6)
        }
        .padding(.horizontal, 13)
        .padding(.vertical, 10)
        .background(ACPTheme.ink.opacity(0.50))
        .overlay(alignment: .top) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
        .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
    }

    private var commandText: String {
        let agent = viewModel.configuration.selectedAgent.isEmpty ? "agent" : viewModel.configuration.selectedAgent
        let cwd = viewModel.configuration.trimmedCWD.isEmpty ? "~" : viewModel.configuration.trimmedCWD
        return "\(agent) @ \(cwd)"
    }
}

struct ACPConnectionSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    @Binding var revealToken: Bool
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding

    var body: some View {
        ACPModulePanel(module: .gateway) {
            VStack(spacing: 12) {
                ACPField(title: "控制台地址") {
                    TextField("http://127.0.0.1:7080", text: binding(\.baseURL))
                        .textInputAutocapitalization(.never)
                        .keyboardType(.URL)
                        .autocorrectionDisabled()
                        .focused(focusedField, equals: .baseURL)
                }

                ACPField(title: "访问令牌") {
                    HStack(spacing: 8) {
                        Group {
                            if revealToken {
                                TextField("没有开启鉴权可留空", text: binding(\.token))
                                    .focused(focusedField, equals: .token)
                            } else {
                                SecureField("没有开启鉴权可留空", text: binding(\.token))
                                    .focused(focusedField, equals: .token)
                            }
                        }
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()

                        Button {
                            revealToken.toggle()
                        } label: {
                            Image(systemName: revealToken ? "eye.slash" : "eye")
                                .foregroundStyle(ACPTheme.text)
                        }
                        .buttonStyle(.plain)
                    }
                }

                HStack(spacing: 10) {
                    ACPTUIButton(
                        title: "同步 Agent",
                        isLoading: viewModel.isLoadingAgents
                    ) {
                        focusedField.wrappedValue = nil
                        Task {
                            await viewModel.refreshHealth()
                            await viewModel.refreshAgents()
                        }
                    }

                    Text("\(viewModel.availableAgents.count) agent\(viewModel.availableAgents.count == 1 ? "" : "s")")
                        .font(ACPFont.mono(11))
                        .foregroundStyle(ACPTheme.softText)

                    Spacer()
                }
            }
        }
    }

    private func binding(_ keyPath: WritableKeyPath<ACPGatewayConfiguration, String>) -> Binding<String> {
        Binding(
            get: { viewModel.configuration[keyPath: keyPath] },
            set: { viewModel.configuration[keyPath: keyPath] = $0 }
        )
    }
}

struct ACPComposerSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding

    var body: some View {
        ACPModulePanel(module: .composer) {
            VStack(spacing: 12) {
                ACPField(title: "Agent") {
                    if viewModel.availableAgents.isEmpty {
                        HStack(spacing: 8) {
                            Image(systemName: "antenna.radiowaves.left.and.right.slash")
                            Text("先同步 Agent 列表")
                        }
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 8) {
                                ForEach(viewModel.availableAgents, id: \.self) { agent in
                                    Button {
                                        viewModel.selectAgent(agent)
                                    } label: {
                                        Text(agent)
                                            .font(.footnote.monospaced().weight(.semibold))
                                            .padding(.horizontal, 10)
                                            .padding(.vertical, 8)
                                            .foregroundStyle(viewModel.isSelectedAgent(agent) ? Color.black : ACPTheme.text)
                                            .background(
                                                viewModel.isSelectedAgent(agent)
                                                ? ACPTheme.accentSoft
                                                : ACPTheme.panelElevated
                                            )
                                            .clipShape(Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                }

                ACPField(title: "工作目录") {
                    TextField("/tmp", text: binding(\.cwd))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused(focusedField, equals: .cwd)
                }

                ACPField(title: "任务描述") {
                    TextEditor(text: $viewModel.prompt)
                        .frame(minHeight: 128)
                        .scrollContentBackground(.hidden)
                        .foregroundStyle(ACPTheme.text)
                        .focused(focusedField, equals: .prompt)
                }

                HStack {
                    ACPTUIButton(
                        title: "开始执行",
                        isLoading: viewModel.isSubmitting,
                        isDisabled: viewModel.isSubmitting,
                        tone: .success
                    ) {
                        focusedField.wrappedValue = nil
                        Task { await viewModel.submitPrompt() }
                    }

                    Spacer()

                    Text(viewModel.configuration.trimmedCWD.isEmpty ? "未设置工作目录" : viewModel.configuration.trimmedCWD)
                        .font(.caption.monospaced())
                        .foregroundStyle(ACPTheme.softText)
                        .lineLimit(1)
                }
            }
        }
    }

    private func binding(_ keyPath: WritableKeyPath<ACPGatewayConfiguration, String>) -> Binding<String> {
        Binding(
            get: { viewModel.configuration[keyPath: keyPath] },
            set: { viewModel.configuration[keyPath: keyPath] = $0 }
        )
    }
}

struct ACPTaskListSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding
    var onSelectTask: (() -> Void)? = nil
    @State private var selectedFilter: ACPTaskQueueFilter = .all
    @State private var queueSearch = ""
    @State private var selectedSort: ACPTaskQueueSort = .newest

    var body: some View {
        ACPModulePanel(module: .queue) {
            VStack(spacing: 10) {
                ACPQueueSearchField(text: $queueSearch, focusedField: focusedField)

                HStack {
                    ACPFilterRail(
                        filters: ACPTaskQueueFilter.allCases,
                        selectedFilter: $selectedFilter,
                        countProvider: count(for:)
                    )

                    Menu {
                        Picker("Sort", selection: $selectedSort) {
                            ForEach(ACPTaskQueueSort.allCases) { option in
                                Text(option.title).tag(option)
                            }
                        }
                    } label: {
                        Label(selectedSort.title, systemImage: "arrow.up.arrow.down")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(ACPTheme.text)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 7)
                            .background(ACPTheme.panelElevated)
                            .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }

                if viewModel.tasks.isEmpty {
                    Text("还没有任务，先发一个 prompt。")
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                        .frame(maxWidth: .infinity, alignment: .leading)
                } else if filteredTasks.isEmpty {
                    Text(emptyStateText)
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                        .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    ForEach(filteredTasks) { task in
                        let detail = viewModel.detail(for: task)
                        let insight = viewModel.insight(for: detail)
                        Button {
                            focusedField.wrappedValue = nil
                            viewModel.selectTask(task.id)
                            onSelectTask?()
                            Task { await viewModel.refreshTask(taskID: task.id) }
                        } label: {
                            ACPTaskRow(
                                task: task,
                                detail: detail,
                                insight: insight,
                                isSelected: viewModel.selectedTaskID == task.id
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private var filteredTasks: [ACPTask] {
        let search = queueSearch.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let filtered = viewModel.tasks.filter { task in
            let detail = viewModel.detail(for: task)
            let matchesFilter = selectedFilter.includes(task: task, detail: detail)
            let matchesSearch: Bool
            if search.isEmpty {
                matchesSearch = true
            } else {
                matchesSearch = [
                    task.prompt,
                    task.agent,
                    task.cwd,
                    task.status,
                    detail.lastActivityLine,
                    detail.resultText
                ]
                .joined(separator: "\n")
                .lowercased()
                .contains(search)
            }

            return matchesFilter && matchesSearch
        }

        return filtered.sorted { lhs, rhs in
            switch selectedSort {
            case .newest:
                return sortDate(lhs, rhs, newestFirst: true)
            case .oldest:
                return sortDate(lhs, rhs, newestFirst: false)
            case .status:
                let left = statusRank(lhs.status)
                let right = statusRank(rhs.status)
                if left == right {
                    return sortDate(lhs, rhs, newestFirst: true)
                }
                return left < right
            case .agent:
                let left = lhs.agent.localizedLowercase
                let right = rhs.agent.localizedLowercase
                if left == right {
                    return sortDate(lhs, rhs, newestFirst: true)
                }
                return left < right
            }
        }
    }

    private func count(for filter: ACPTaskQueueFilter) -> Int {
        viewModel.tasks.reduce(into: 0) { result, task in
            if filter.includes(task: task, detail: viewModel.detail(for: task)) {
                result += 1
            }
        }
    }

    private var emptyStateText: String {
        if queueSearch.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false {
            return "没有匹配当前搜索词和过滤条件的任务。"
        }

        switch selectedFilter {
        case .all:
            return "还没有任务，先发一个 prompt。"
        case .running:
            return "当前没有运行中或排队中的任务。"
        case .approval:
            return "当前没有等待人工批准的任务。"
        case .completed:
            return "当前没有已完成任务。"
        case .failed:
            return "当前没有失败任务。"
        }
    }

    private func sortDate(_ lhs: ACPTask, _ rhs: ACPTask, newestFirst: Bool) -> Bool {
        let left = lhs.updatedDate ?? lhs.createdDate ?? .distantPast
        let right = rhs.updatedDate ?? rhs.createdDate ?? .distantPast
        return newestFirst ? left > right : left < right
    }

    private func statusRank(_ status: String) -> Int {
        switch status {
        case "running":
            return 0
        case "pending":
            return 1
        case "completed":
            return 2
        case "failed", "cancelled":
            return 3
        default:
            return 4
        }
    }
}
