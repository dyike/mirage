import SwiftUI

struct ACPHeaderSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        ACPPanel {
            HStack(alignment: .top, spacing: 14) {
                VStack(alignment: .leading, spacing: 6) {
                    Text("ACP Gateway Workspace")
                        .font(.system(.title3, design: .rounded, weight: .bold))
                        .foregroundStyle(.white)
                    Text("把连接配置、任务编排、AI 详情洞察和底层事件流放进同一个工作台。")
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                }
                Spacer()
                ACPHealthBadge(state: viewModel.healthState)
            }
        }
    }
}

struct ACPConnectionSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    @Binding var revealToken: Bool
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding

    var body: some View {
        ACPModulePanel(module: .gateway) {
            VStack(spacing: 12) {
                ACPField(title: "Base URL") {
                    TextField("http://127.0.0.1:7080", text: binding(\.baseURL))
                        .textInputAutocapitalization(.never)
                        .keyboardType(.URL)
                        .autocorrectionDisabled()
                        .focused(focusedField, equals: .baseURL)
                }

                ACPField(title: "Bearer Token") {
                    HStack(spacing: 8) {
                        Group {
                            if revealToken {
                                TextField("leave empty if auth is disabled", text: binding(\.token))
                                    .focused(focusedField, equals: .token)
                            } else {
                                SecureField("leave empty if auth is disabled", text: binding(\.token))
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
                    Button {
                        focusedField.wrappedValue = nil
                        Task {
                            await viewModel.refreshHealth()
                            await viewModel.refreshAgents()
                        }
                    } label: {
                        HStack(spacing: 8) {
                            if viewModel.isLoadingAgents {
                                ProgressView()
                                    .controlSize(.small)
                            }
                            Text("Refresh Agents")
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(ACPTheme.accent)

                    Text("\(viewModel.availableAgents.count) agent\(viewModel.availableAgents.count == 1 ? "" : "s")")
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)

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
                        Text("先刷新 Agent 列表")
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
                                            .font(.footnote.weight(.semibold))
                                            .padding(.horizontal, 10)
                                            .padding(.vertical, 8)
                                            .foregroundStyle(viewModel.isSelectedAgent(agent) ? Color.black : ACPTheme.text)
                                            .background(
                                                viewModel.isSelectedAgent(agent)
                                                ? ACPTheme.good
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

                ACPField(title: "Working Directory (cwd)") {
                    TextField("/tmp", text: binding(\.cwd))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused(focusedField, equals: .cwd)
                }

                ACPField(title: "Prompt") {
                    TextEditor(text: $viewModel.prompt)
                        .frame(minHeight: 128)
                        .scrollContentBackground(.hidden)
                        .foregroundStyle(ACPTheme.text)
                        .focused(focusedField, equals: .prompt)
                }

                HStack {
                    Button {
                        focusedField.wrappedValue = nil
                        Task { await viewModel.submitPrompt() }
                    } label: {
                        HStack(spacing: 8) {
                            if viewModel.isSubmitting {
                                ProgressView()
                                    .controlSize(.small)
                            }
                            Text("POST /api/tasks")
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(ACPTheme.accent)
                    .disabled(viewModel.isSubmitting)

                    Spacer()

                    Text(viewModel.configuration.trimmedCWD.isEmpty ? "cwd 未设置" : viewModel.configuration.trimmedCWD)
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

struct ACPReferenceSection: View {
    var body: some View {
        ACPModulePanel(module: .reference) {
            Text(
"""
GET   /healthz
GET   /api/agents
POST  /api/tasks               {agent, prompt, cwd}
GET   /api/tasks/{id}
GET   /api/tasks/{id}/stream   SSE: status | event | permission
POST  /api/tasks/{id}/approve  {toolCallId, optionId}
"""
            )
            .font(.caption.monospaced())
            .foregroundStyle(ACPTheme.softText)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}
