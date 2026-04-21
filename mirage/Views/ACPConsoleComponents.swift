import SwiftUI

enum ACPTheme {
    static let canvas = Color(red: 0.05, green: 0.06, blue: 0.08)
    static let panel = Color(red: 0.09, green: 0.10, blue: 0.13)
    static let panelElevated = Color(red: 0.12, green: 0.14, blue: 0.18)
    static let accent = Color(red: 0.39, green: 0.63, blue: 1.0)
    static let good = Color(red: 0.55, green: 0.82, blue: 0.49)
    static let warn = Color(red: 1.0, green: 0.81, blue: 0.42)
    static let danger = Color(red: 0.96, green: 0.45, blue: 0.45)
    static let text = Color.white
    static let mutedText = Color.white.opacity(0.66)
    static let softText = Color.white.opacity(0.46)

    static func elevated(for tone: ACPEventTone) -> Color {
        color(for: tone).opacity(0.16)
    }

    static func color(for tone: ACPEventTone) -> Color {
        switch tone {
        case .status:
            return accent
        case .thinking:
            return Color(red: 0.74, green: 0.62, blue: 1.0)
        case .tool:
            return warn
        case .success:
            return good
        case .error:
            return danger
        }
    }
}

enum ACPModuleKind: String, CaseIterable, Identifiable {
    case gateway
    case composer
    case queue
    case workspace
    case reference
    case context
    case conversation
    case actionCenter
    case trace

    var id: String { rawValue }

    var title: String {
        switch self {
        case .gateway:
            return "Gateway"
        case .composer:
            return "Task Composer"
        case .queue:
            return "Task Queue"
        case .workspace:
            return "AI Workspace"
        case .reference:
            return "Reference"
        case .context:
            return "Context"
        case .conversation:
            return "Conversation"
        case .actionCenter:
            return "Action Center"
        case .trace:
            return "Trace"
        }
    }

    var summary: String {
        switch self {
        case .gateway:
            return "Gateway health, auth token and agent discovery."
        case .composer:
            return "Prompt, cwd and agent selection for new runs."
        case .queue:
            return "Recent runs with live status and quick switching."
        case .workspace:
            return "AI-native task detail with reasoning, actions and trace."
        case .reference:
            return "HTTP endpoints and payload cheat sheet."
        case .context:
            return "Who is running, where it runs, and what was asked."
        case .conversation:
            return "Assistant answer and reasoning output."
        case .actionCenter:
            return "Human approvals and intervention points."
        case .trace:
            return "Low-level event stream for debugging."
        }
    }

    var icon: String {
        switch self {
        case .gateway:
            return "network"
        case .composer:
            return "square.and.pencil"
        case .queue:
            return "list.bullet.rectangle"
        case .workspace:
            return "sparkles.rectangle.stack"
        case .reference:
            return "book.closed"
        case .context:
            return "tray.full"
        case .conversation:
            return "bubble.left.and.bubble.right"
        case .actionCenter:
            return "shield.lefthalf.filled"
        case .trace:
            return "waveform.path.ecg.rectangle"
        }
    }

    var tone: ACPEventTone {
        switch self {
        case .gateway, .composer, .queue, .context, .trace, .reference:
            return .status
        case .workspace, .conversation:
            return .thinking
        case .actionCenter:
            return .tool
        }
    }
}

struct ACPModuleRail: View {
    let modules: [ACPModuleKind]
    @Binding var selectedModule: ACPModuleKind

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(modules) { module in
                    Button {
                        selectedModule = module
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: module.icon)
                            Text(module.title)
                        }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(selectedModule == module ? Color.black : ACPTheme.color(for: module.tone))
                        .padding(.horizontal, 10)
                        .padding(.vertical, 7)
                        .background(selectedModule == module ? ACPTheme.color(for: module.tone) : ACPTheme.elevated(for: module.tone))
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

struct ACPFilterRail: View {
    let filters: [ACPTaskQueueFilter]
    @Binding var selectedFilter: ACPTaskQueueFilter
    let countProvider: (ACPTaskQueueFilter) -> Int

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(filters) { filter in
                    Button {
                        selectedFilter = filter
                    } label: {
                        HStack(spacing: 6) {
                            Text(filter.title)
                            Text("\(countProvider(filter))")
                                .foregroundStyle(selectedFilter == filter ? Color.black.opacity(0.72) : ACPTheme.softText)
                        }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(selectedFilter == filter ? Color.black : ACPTheme.text)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 7)
                        .background(selectedFilter == filter ? ACPTheme.text : ACPTheme.panelElevated)
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

struct ACPWorkspaceTabRail: View {
    let tabs: [ACPWorkspaceTab]
    @Binding var selectedTab: ACPWorkspaceTab

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(tabs) { tab in
                    Button {
                        selectedTab = tab
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: tab.icon)
                            Text(tab.title)
                        }
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(selectedTab == tab ? Color.black : ACPTheme.text)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 7)
                        .background(selectedTab == tab ? ACPTheme.good : ACPTheme.panelElevated)
                        .clipShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }
}

struct ACPQueueSearchField: View {
    @Binding var text: String
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding? = nil

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(ACPTheme.softText)
            searchField

            if text.isEmpty == false {
                Button {
                    text = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(ACPTheme.softText)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(Color.black.opacity(0.28))
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
    }

    @ViewBuilder
    private var searchField: some View {
        if let focusedField {
            TextField("Search by prompt, agent, cwd or status", text: $text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .foregroundStyle(ACPTheme.text)
                .focused(focusedField, equals: .queueSearch)
        } else {
            TextField("Search by prompt, agent, cwd or status", text: $text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .foregroundStyle(ACPTheme.text)
        }
    }
}

struct ACPModulePanel<Content: View>: View {
    let module: ACPModuleKind
    @ViewBuilder let content: Content

    var body: some View {
        ACPPanel {
            VStack(alignment: .leading, spacing: 14) {
                HStack(alignment: .top, spacing: 12) {
                    ZStack {
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .fill(ACPTheme.elevated(for: module.tone))
                        Image(systemName: module.icon)
                            .foregroundStyle(ACPTheme.color(for: module.tone))
                    }
                    .frame(width: 38, height: 38)

                    VStack(alignment: .leading, spacing: 4) {
                        Text(module.title)
                            .font(.subheadline.weight(.bold))
                            .foregroundStyle(ACPTheme.text)
                        Text(module.summary)
                            .font(.caption)
                            .foregroundStyle(ACPTheme.softText)
                    }
                    Spacer()
                }

                content
            }
        }
    }
}

struct ACPPanel<Content: View>: View {
    var title: String?
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let title {
                Text(title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(ACPTheme.softText)
                    .textCase(.uppercase)
            }

            content
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.panel)
        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(Color.white.opacity(0.06), lineWidth: 1)
        )
    }
}

struct ACPField<Content: View>: View {
    let title: String
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title)
                .font(.caption)
                .foregroundStyle(ACPTheme.softText)
            content
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .background(Color.black.opacity(0.28))
                .foregroundStyle(ACPTheme.text)
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
    }
}

struct ACPSectionTitle: View {
    let title: String
    let subtitle: String

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(ACPTheme.text)
            Text(subtitle)
                .font(.caption)
                .foregroundStyle(ACPTheme.softText)
        }
    }
}

struct ACPConversationBubble<Content: View>: View {
    let role: String
    let icon: String
    let tone: ACPEventTone
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: icon)
                    .foregroundStyle(ACPTheme.color(for: tone))
                Text(role)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(ACPTheme.color(for: tone))
            }

            content
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.panelElevated)
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
    }
}

struct ACPMetaRow: View {
    let label: String
    let value: String

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(ACPTheme.softText)
                .frame(width: 82, alignment: .leading)
            Text(value.isEmpty ? "—" : value)
                .font(.caption.monospaced())
                .foregroundStyle(ACPTheme.text)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct ACPTaskRow: View {
    let task: ACPTask
    let detail: ACPTaskDetailState
    let insight: ACPTaskInsight
    let isSelected: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(task.agent)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(ACPTheme.text)
                    Text(task.prompt)
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                        .lineLimit(2)
                }
                Spacer()
                ACPStatusPill(status: task.status)
            }

            Text(insight.headline)
                .font(.footnote.weight(.medium))
                .foregroundStyle(ACPTheme.text.opacity(0.92))
                .lineLimit(1)

            Text(insight.summary)
                .font(.caption)
                .foregroundStyle(ACPTheme.softText)
                .lineLimit(2)

            HStack {
                Text(task.updatedAt)
                    .font(.caption.monospaced())
                    .foregroundStyle(ACPTheme.softText)
                Spacer()
                if detail.pendingPermissionCount > 0 {
                    Text("approval")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(ACPTheme.warn)
                } else if detail.isStreaming {
                    Text("live")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(ACPTheme.good)
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(isSelected ? Color(red: 0.14, green: 0.18, blue: 0.25) : ACPTheme.panelElevated)
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .stroke(isSelected ? ACPTheme.accent.opacity(0.55) : Color.white.opacity(0.05), lineWidth: 1)
        )
    }
}

struct ACPStatusPill: View {
    let status: String

    var body: some View {
        Text(status.localizedACPStatus)
            .font(.caption.weight(.bold))
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .foregroundStyle(status.acpStatusColor)
            .background(status.acpStatusColor.opacity(0.16))
            .clipShape(Capsule())
    }
}

struct ACPHealthBadge: View {
    let state: ACPHealthState

    var body: some View {
        Text(label)
            .font(.caption.weight(.bold))
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .foregroundStyle(color)
            .background(color.opacity(0.15))
            .clipShape(Capsule())
    }

    private var label: String {
        switch state {
        case .idle:
            return "checking…"
        case .online:
            return "online"
        case .error:
            return "offline"
        }
    }

    private var color: Color {
        switch state {
        case .idle:
            return ACPTheme.warn
        case .online:
            return ACPTheme.good
        case .error:
            return ACPTheme.danger
        }
    }
}

private extension String {
    var localizedACPStatus: String {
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

    var acpStatusColor: Color {
        switch self {
        case "pending":
            return ACPTheme.warn
        case "running":
            return ACPTheme.accent
        case "completed":
            return ACPTheme.good
        case "failed", "cancelled":
            return ACPTheme.danger
        default:
            return Color.gray
        }
    }
}

extension Date {
    var acpClock: String {
        let formatter = DateFormatter()
        formatter.dateFormat = "HH:mm:ss.SSS"
        return formatter.string(from: self)
    }
}
