import SwiftUI

struct ACPConsoleView: View {
    @StateObject private var viewModel = ACPConsoleViewModel()
    @State private var revealToken = false

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                headerPanel
                connectionPanel
                submitPanel
                tasksPanel
                liveTaskPanel
                cheatsheetPanel
            }
            .padding(16)
        }
        .background(Color(red: 0.06, green: 0.07, blue: 0.09).ignoresSafeArea())
        .navigationTitle("ACP Gateway")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(Color(red: 0.06, green: 0.07, blue: 0.09), for: .navigationBar)
        .toolbarBackground(.visible, for: .navigationBar)
        .toolbarColorScheme(.dark, for: .navigationBar)
        .preferredColorScheme(.dark)
        .task {
            await viewModel.loadIfNeeded()
        }
        .refreshable {
            await viewModel.refreshHealth()
            await viewModel.refreshAgents()
        }
        .alert("请求失败", isPresented: errorBinding) {
            Button("知道了") {
                viewModel.clearError()
            }
        } message: {
            Text(viewModel.lastErrorMessage ?? "")
        }
    }

    private var headerPanel: some View {
        ACPPanel {
            HStack {
                VStack(alignment: .leading, spacing: 6) {
                    Text("acp-gateway console")
                        .font(.system(.title3, design: .rounded, weight: .bold))
                        .foregroundStyle(.white)
                    Text("参考网关自带 Web 控制台，直接在这一页处理 task、permission 和 SSE。")
                        .font(.footnote)
                        .foregroundStyle(Color.white.opacity(0.66))
                }
                Spacer()
                Text(healthLabel)
                    .font(.caption.weight(.bold))
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .foregroundStyle(healthColor)
                    .background(healthColor.opacity(0.16))
                    .clipShape(Capsule())
            }
        }
    }

    private var connectionPanel: some View {
        ACPPanel(title: "Connection") {
            VStack(spacing: 12) {
                ACPDarkField(title: "Base URL") {
                    TextField(
                        "http://127.0.0.1:7080",
                        text: Binding(
                            get: { viewModel.configuration.baseURL },
                            set: { viewModel.configuration.baseURL = $0 }
                        )
                    )
                    .textInputAutocapitalization(.never)
                    .keyboardType(.URL)
                    .autocorrectionDisabled()
                }

                ACPDarkField(title: "Bearer token") {
                    HStack(spacing: 8) {
                        Group {
                            if revealToken {
                                TextField(
                                    "leave empty if auth is disabled",
                                    text: Binding(
                                        get: { viewModel.configuration.token },
                                        set: { viewModel.configuration.token = $0 }
                                    )
                                )
                            } else {
                                SecureField(
                                    "leave empty if auth is disabled",
                                    text: Binding(
                                        get: { viewModel.configuration.token },
                                        set: { viewModel.configuration.token = $0 }
                                    )
                                )
                            }
                        }
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()

                        Button {
                            revealToken.toggle()
                        } label: {
                            Image(systemName: revealToken ? "eye.slash" : "eye")
                                .foregroundStyle(Color.white.opacity(0.78))
                        }
                        .buttonStyle(.plain)
                    }
                }

                HStack(spacing: 10) {
                    Button {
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
                            Text("Refresh agents")
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(Color(red: 0.42, green: 0.64, blue: 1.0))

                    Text("\(viewModel.availableAgents.count) agent\(viewModel.availableAgents.count == 1 ? "" : "s")")
                        .font(.footnote)
                        .foregroundStyle(Color.white.opacity(0.58))

                    Spacer()
                }
            }
        }
    }

    private var submitPanel: some View {
        ACPPanel(title: "Submit task") {
            VStack(spacing: 12) {
                ACPDarkField(title: "Agent") {
                    if viewModel.availableAgents.isEmpty {
                        Text("先刷新 Agent 列表")
                            .font(.footnote)
                            .foregroundStyle(Color.white.opacity(0.5))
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
                                            .foregroundStyle(viewModel.isSelectedAgent(agent) ? Color.black : Color.white)
                                            .background(
                                                viewModel.isSelectedAgent(agent)
                                                ? Color(red: 0.55, green: 0.82, blue: 0.49)
                                                : Color.white.opacity(0.08)
                                            )
                                            .clipShape(Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                }

                ACPDarkField(title: "Working directory (cwd)") {
                    TextField(
                        "/tmp",
                        text: Binding(
                            get: { viewModel.configuration.cwd },
                            set: { viewModel.configuration.cwd = $0 }
                        )
                    )
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                }

                ACPDarkField(title: "Prompt") {
                    TextEditor(text: $viewModel.prompt)
                        .frame(minHeight: 120)
                        .scrollContentBackground(.hidden)
                        .foregroundStyle(.white)
                }

                HStack {
                    Button {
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
                    .tint(Color(red: 0.42, green: 0.64, blue: 1.0))
                    .disabled(viewModel.isSubmitting)

                    Spacer()

                    Text(viewModel.configuration.trimmedCWD.isEmpty ? "cwd 未设置" : viewModel.configuration.trimmedCWD)
                        .font(.caption.monospaced())
                        .foregroundStyle(Color.white.opacity(0.5))
                        .lineLimit(1)
                }
            }
        }
    }

    private var tasksPanel: some View {
        ACPPanel(title: "Tasks") {
            VStack(spacing: 10) {
                if viewModel.tasks.isEmpty {
                    Text("还没有任务")
                        .font(.footnote)
                        .foregroundStyle(Color.white.opacity(0.5))
                        .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    ForEach(viewModel.tasks) { task in
                        Button {
                            viewModel.selectTask(task.id)
                            Task { await viewModel.refreshTask(taskID: task.id) }
                        } label: {
                            ACPTaskRow(
                                task: task,
                                detail: viewModel.detail(for: task),
                                isSelected: viewModel.selectedTaskID == task.id
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
    }

    private var liveTaskPanel: some View {
        ACPPanel(title: "Live task") {
            if let detail = viewModel.selectedDetail {
                VStack(spacing: 14) {
                    HStack(spacing: 10) {
                        Text(detail.task.id)
                            .font(.caption.monospaced())
                            .foregroundStyle(Color.white.opacity(0.7))
                        ACPStatusPill(status: detail.task.status)
                        Spacer()
                        if detail.isStreaming {
                            Text("LIVE")
                                .font(.caption.weight(.bold))
                                .foregroundStyle(Color.green)
                        }
                    }

                    consoleBox(title: "Result", text: detail.resultText.isEmpty ? "—" : detail.resultText)

                    if detail.thinkingText.isEmpty == false {
                        consoleBox(title: "Thinking", text: detail.thinkingText)
                    }

                    if detail.permissionPrompts.isEmpty == false {
                        permissionSection(detail: detail)
                    }

                    streamSection(detail: detail)
                }
                .task(id: detail.task.id) {
                    await viewModel.refreshTask(taskID: detail.task.id)
                }
            } else {
                Text("先创建或选中一个 task")
                    .font(.footnote)
                    .foregroundStyle(Color.white.opacity(0.5))
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private var cheatsheetPanel: some View {
        ACPPanel(title: "API cheatsheet") {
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
            .foregroundStyle(Color.white.opacity(0.62))
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func consoleBox(title: String, text: String) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(.caption)
                .foregroundStyle(Color.white.opacity(0.54))
            Text(text)
                .font(.caption.monospaced())
                .foregroundStyle(.white)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .background(Color.black.opacity(0.28))
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
        }
    }

    private func permissionSection(detail: ACPConsoleViewModel.TaskDetail) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Permission")
                .font(.caption)
                .foregroundStyle(Color.white.opacity(0.54))

            ForEach(detail.permissionPrompts) { permission in
                VStack(alignment: .leading, spacing: 10) {
                    Text(permission.prompt.title)
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Color(red: 1.0, green: 0.81, blue: 0.42))

                    Text("kind=\(permission.prompt.kind) · toolCallId=\(permission.prompt.toolCallId)")
                        .font(.caption.monospaced())
                        .foregroundStyle(Color.white.opacity(0.52))

                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(permission.prompt.options) { option in
                                Button(option.name) {
                                    Task {
                                        await viewModel.approve(
                                            optionID: option.optionId,
                                            promptID: permission.id,
                                            taskID: detail.task.id
                                        )
                                    }
                                }
                                .buttonStyle(.bordered)
                                .tint(option.kind.hasPrefix("reject") ? Color.gray : Color(red: 1.0, green: 0.81, blue: 0.42))
                                .disabled(permission.isSubmitting)
                            }
                        }
                    }

                    if let submitted = permission.submittedOptionID {
                        Text("已提交: \(submitted)")
                            .font(.caption)
                            .foregroundStyle(Color.green)
                    }

                    if let error = permission.errorMessage {
                        Text(error)
                            .font(.caption)
                            .foregroundStyle(Color.red)
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color(red: 0.21, green: 0.17, blue: 0.08))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .stroke(Color(red: 1.0, green: 0.81, blue: 0.42).opacity(0.35), lineWidth: 1)
                )
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
        }
    }

    private func streamSection(detail: ACPConsoleViewModel.TaskDetail) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("SSE stream")
                    .font(.caption)
                    .foregroundStyle(Color.white.opacity(0.54))
                Spacer()
                Button("Clear") {
                    viewModel.clearEventLog(taskID: detail.task.id)
                }
                .buttonStyle(.bordered)
                .tint(.gray)
                Text("\(detail.eventLog.count) events")
                    .font(.caption)
                    .foregroundStyle(Color.white.opacity(0.48))
            }

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 8) {
                    ForEach(detail.eventLog) { item in
                        VStack(alignment: .leading, spacing: 4) {
                            Text("[\(item.timestamp.acpClock)] \(item.kind)")
                                .font(.caption.monospaced())
                                .foregroundStyle(eventColor(item.tone))
                            Text(item.body)
                                .font(.caption.monospaced())
                                .foregroundStyle(Color.white.opacity(0.88))
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
            }
            .frame(minHeight: 220, maxHeight: 360)
            .padding(12)
            .background(Color.black.opacity(0.28))
            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
        }
    }

    private var healthLabel: String {
        switch viewModel.healthState {
        case .idle:
            return "checking…"
        case .online:
            return "online"
        case .error:
            return "offline"
        }
    }

    private var healthColor: Color {
        switch viewModel.healthState {
        case .idle:
            return Color.orange
        case .online:
            return Color.green
        case .error:
            return Color.red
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
}

private struct ACPTaskRow: View {
    let task: ACPTask
    let detail: ACPConsoleViewModel.TaskDetail
    let isSelected: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 5) {
                    Text(task.agent)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.white)
                    Text(task.prompt)
                        .font(.footnote)
                        .foregroundStyle(Color.white.opacity(0.6))
                        .lineLimit(2)
                }
                Spacer()
                ACPStatusPill(status: task.status)
            }

            if let summary = task.terminalSummary ?? nonEmpty(detail.outputText), summary.isEmpty == false {
                Text(summary)
                    .font(.caption)
                    .foregroundStyle(Color.white.opacity(0.86))
                    .lineLimit(2)
            }

            HStack {
                Text(task.updatedAt)
                    .font(.caption.monospaced())
                    .foregroundStyle(Color.white.opacity(0.48))
                Spacer()
                if detail.permissionPrompts.contains(where: { $0.submittedOptionID == nil }) {
                    Text("permission")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(Color(red: 1.0, green: 0.81, blue: 0.42))
                } else if detail.isStreaming {
                    Text("live")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(Color.green)
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(isSelected ? Color(red: 0.13, green: 0.16, blue: 0.21) : Color(red: 0.09, green: 0.11, blue: 0.14))
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .stroke(isSelected ? Color(red: 0.42, green: 0.64, blue: 1.0).opacity(0.6) : Color.white.opacity(0.06), lineWidth: 1)
        )
    }

    private func nonEmpty(_ value: String) -> String? {
        value.isEmpty ? nil : value
    }
}

private struct ACPPanel<Content: View>: View {
    var title: String?
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let title {
                Text(title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Color.white.opacity(0.5))
                    .textCase(.uppercase)
            }

            content
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(red: 0.09, green: 0.10, blue: 0.13))
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(Color.white.opacity(0.06), lineWidth: 1)
        )
    }
}

private struct ACPDarkField<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(.caption)
                .foregroundStyle(Color.white.opacity(0.5))
            content
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .background(Color.black.opacity(0.28))
                .foregroundStyle(.white)
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
        }
    }
}

private struct ACPStatusPill: View {
    let status: String

    var body: some View {
        Text(status.localizedStatusLabel)
            .font(.caption.weight(.bold))
            .padding(.horizontal, 9)
            .padding(.vertical, 5)
            .foregroundStyle(status.statusColor)
            .background(status.statusColor.opacity(0.12))
            .clipShape(Capsule())
    }
}

private func eventColor(_ tone: ACPConsoleViewModel.EventLogItem.Tone) -> Color {
    switch tone {
    case .status:
        return Color(red: 0.42, green: 0.64, blue: 1.0)
    case .thinking:
        return Color(red: 0.76, green: 0.60, blue: 1.0)
    case .tool:
        return Color(red: 1.0, green: 0.81, blue: 0.42)
    case .success:
        return Color.green
    case .error:
        return Color.red
    }
}

private extension Date {
    var acpClock: String {
        let formatter = DateFormatter()
        formatter.dateFormat = "HH:mm:ss.SSS"
        return formatter.string(from: self)
    }
}

private extension String {
    var localizedStatusLabel: String {
        switch self {
        case "pending":
            return "待执行"
        case "running":
            return "运行中"
        case "completed":
            return "已完成"
        case "failed":
            return "失败"
        case "cancelled":
            return "已取消"
        default:
            return self
        }
    }

    var statusColor: Color {
        switch self {
        case "pending":
            return Color(red: 1.0, green: 0.81, blue: 0.42)
        case "running":
            return Color(red: 0.42, green: 0.64, blue: 1.0)
        case "completed":
            return Color.green
        case "failed", "cancelled":
            return Color.red
        default:
            return Color.gray
        }
    }
}
