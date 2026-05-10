import SwiftUI

// Tokens copied from `mirage-design-system/project/colors_and_type.css`.
// Hub palette drives the iOS-native chrome (sidebar, cards, top bars).
// ACPTheme (in ACPConsoleComponents.swift) drives the paper-and-ink TUI.
enum AgentHubPalette {
    static let blue = Color(red: 0.0,    green: 0.4784, blue: 1.0)
    static let green = Color(red: 0.2,   green: 0.7804, blue: 0.349)
    static let orange = Color(red: 1.0,  green: 0.5804, blue: 0.0)
    static let gray = Color(red: 0.5608, green: 0.5804, blue: 0.6392)
    static let text = Color(red: 0.1098, green: 0.1098, blue: 0.1294)
    static let secondaryText = Color(red: 0.451, green: 0.4784, blue: 0.5412)
    static let background = Color(red: 0.9647, green: 0.9765, blue: 0.9922)
    static let card = Color.white
    static let divider = Color.black.opacity(0.07)
    static let cardShadow = Color.black.opacity(0.05)
}

struct MirageWordmark: View {
    var tagline: String? = "// local agents"

    var body: some View {
        HStack(spacing: 8) {
            Text("MIRAGE")
                .font(ACPFont.mono(18, weight: .bold))
                .tracking(2.2)
                .foregroundStyle(ACPTheme.accent)
            if let tagline {
                Text(tagline)
                    .font(ACPFont.mono(11, weight: .medium))
                    .foregroundStyle(ACPTheme.softText)
            }
        }
    }
}

enum HubHealthState {
    case online
    case checking
    case offline

    var label: String {
        switch self {
        case .online: return "在线"
        case .checking: return "checking…"
        case .offline: return "离线"
        }
    }

    var color: Color {
        switch self {
        case .online: return AgentHubPalette.green
        case .checking: return AgentHubPalette.orange
        case .offline: return Color(red: 0.85, green: 0.18, blue: 0.14)
        }
    }
}

struct HubHealthBadge: View {
    let state: HubHealthState
    var labelOverride: String?

    init(state: HubHealthState, labelOverride: String? = nil) {
        self.state = state
        self.labelOverride = labelOverride
    }

    init(_ acpState: ACPHealthState) {
        switch acpState {
        case .online: self.state = .online
        case .idle: self.state = .checking
        case .error: self.state = .offline
        }
        self.labelOverride = nil
    }

    var body: some View {
        HStack(spacing: 7) {
            Circle()
                .fill(state.color)
                .frame(width: 7, height: 7)
                .shadow(color: state.color.opacity(0.85), radius: 5)
            Text(labelOverride ?? state.label)
        }
        .font(.system(size: 12, weight: .semibold))
        .padding(.horizontal, 10)
        .padding(.vertical, 5)
        .foregroundStyle(state.color)
        .background(state.color.opacity(0.14))
        .clipShape(Capsule())
    }
}

enum HubIconTone {
    case blue, orange, green, gray

    var color: Color {
        switch self {
        case .blue: return AgentHubPalette.blue
        case .orange: return AgentHubPalette.orange
        case .green: return AgentHubPalette.green
        case .gray: return AgentHubPalette.gray
        }
    }
}

struct HubIconTile: View {
    let icon: String
    var tint: Color
    var size: CGFloat = 32

    init(icon: String, tone: HubIconTone, size: CGFloat = 32) {
        self.icon = icon
        self.tint = tone.color
        self.size = size
    }

    init(icon: String, tint: Color, size: CGFloat = 32) {
        self.icon = icon
        self.tint = tint
        self.size = size
    }

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(tint.opacity(0.14))
            Image(systemName: icon)
                .font(.system(size: size * 0.5, weight: .semibold))
                .foregroundStyle(tint)
        }
        .frame(width: size, height: size)
    }
}

struct HubField<Content: View>: View {
    let label: String
    var hint: String?
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label)
                .font(.system(size: 11, weight: .semibold))
                .tracking(0.66)
                .textCase(.uppercase)
                .foregroundStyle(AgentHubPalette.secondaryText)

            content
                .font(.system(size: 14, design: .monospaced))
                .foregroundStyle(AgentHubPalette.text)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12)
                .padding(.vertical, 11)
                .background(Color(red: 0.949, green: 0.957, blue: 0.973))
                .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))

            if let hint {
                Text(hint)
                    .font(.system(size: 12))
                    .foregroundStyle(AgentHubPalette.secondaryText)
            }
        }
    }
}

struct HubStatusPill: View {
    let label: String
    var tone: HubIconTone = .green

    var body: some View {
        Text(label)
            .font(.system(size: 11, weight: .semibold))
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .foregroundStyle(tone.color)
            .background(tone.color.opacity(0.14))
            .clipShape(Capsule())
    }
}

struct HubMetric: Identifiable {
    let id = UUID()
    let label: String
    let value: String
    var tint: Color = AgentHubPalette.text
}

struct HubMetricGrid: View {
    let items: [HubMetric]

    var body: some View {
        let pairs = stride(from: 0, to: items.count, by: 2).map { idx -> (HubMetric, HubMetric?) in
            (items[idx], idx + 1 < items.count ? items[idx + 1] : nil)
        }
        VStack(spacing: 14) {
            ForEach(Array(pairs.enumerated()), id: \.offset) { _, pair in
                HStack(alignment: .top, spacing: 14) {
                    metricCell(pair.0)
                    if let second = pair.1 {
                        metricCell(second)
                    } else {
                        Spacer().frame(maxWidth: .infinity)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func metricCell(_ metric: HubMetric) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(metric.label)
                .font(.system(size: 12))
                .foregroundStyle(AgentHubPalette.secondaryText)
            Text(metric.value)
                .font(.system(size: 22, weight: .bold, design: .monospaced))
                .foregroundStyle(metric.tint)
                .lineLimit(1)
                .minimumScaleFactor(0.7)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct HubCardHeader: View {
    let title: String
    var action: AnyView?

    init(_ title: String, action: AnyView? = nil) {
        self.title = title
        self.action = action
    }

    var body: some View {
        HStack {
            Text(title)
                .font(.system(size: 15, weight: .bold))
                .foregroundStyle(AgentHubPalette.text)
            Spacer()
            if let action {
                action
            }
        }
    }
}
