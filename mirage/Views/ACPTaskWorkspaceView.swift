import SwiftUI

struct ACPTaskWorkspaceView: View {
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        ACPModulePanel(module: .workspace) {
            if let detail = viewModel.selectedDetail {
                let insight = viewModel.insight(for: detail)

                ACPTaskChatTranscript(detail: detail, insight: insight, viewModel: viewModel)
                .task(id: detail.task.id) {
                    await viewModel.refreshTask(taskID: detail.task.id)
                }
            } else {
                VStack(alignment: .leading, spacing: 12) {
                    ACPIconTile(icon: "cursorarrow.click.2", tone: .thinking)
                    Text("选择一个 task")
                        .font(.headline.weight(.bold))
                        .foregroundStyle(ACPTheme.text)
                    Text("从 Queue 里打开一次运行，或者先在 Compose 投递 prompt。这里会显示回答、reasoning、审批和底层 trace。")
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(2)
            }
        }
    }
}

private struct ACPTaskChatTranscript: View {
    let detail: ACPTaskDetailState
    let insight: ACPTaskInsight
    @ObservedObject var viewModel: ACPConsoleViewModel
    @State private var showsContext = false
    @State private var showsReasoning = false
    @State private var showsTrace = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header

            VStack(spacing: 16) {
                ACPChatBubble(role: "You", icon: "person.fill", tone: .status, side: .user) {
                    Text(detail.task.prompt)
                        .font(.body.monospaced())
                        .foregroundStyle(ACPTheme.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                }

                if detail.permissionPrompts.isEmpty == false {
                    ACPChatSystemBlock(tone: .tool) {
                        ACPActionCenterCard(detail: detail, viewModel: viewModel)
                    }
                }

                ACPChatBubble(role: detail.task.agent, icon: "sparkles", tone: answerTone, side: .agent) {
                    Text(detail.resultText.isEmpty ? detail.answerPlaceholder : detail.resultText)
                        .font(.body)
                        .foregroundStyle(ACPTheme.text)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                }

                ACPChatNotice(title: insight.headline, message: insight.nextAction, tone: noticeTone)

                disclosureRow

                if showsReasoning {
                    ACPChatSystemBlock(tone: .thinking) {
                        ACPReasoningCard(detail: detail)
                    }
                }

                if showsContext {
                    ACPChatSystemBlock(tone: .status) {
                        ACPRunContextCard(detail: detail)
                    }
                }

                if showsTrace {
                    ACPChatSystemBlock(tone: .status) {
                        ACPTraceCard(detail: detail, viewModel: viewModel)
                    }
                }
            }
            .padding(.top, 16)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 5) {
                    Text("RUN \(detail.task.id.prefix(8))")
                        .font(ACPFont.mono(11, weight: .bold))
                        .foregroundStyle(ACPTheme.accent)
                    Text(insight.summary)
                        .font(ACPFont.mono(12))
                        .foregroundStyle(ACPTheme.mutedText)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                ACPStatusPill(status: detail.task.status)
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ACPMiniChip(text: detail.task.agent, icon: "terminal", tint: ACPTheme.accent)
                    ACPMiniChip(text: shortUpdatedAt, icon: "clock", tint: ACPTheme.softText)
                    ACPMiniChip(text: detail.task.cwd.isEmpty ? "cwd: none" : detail.task.cwd, icon: "folder", tint: ACPTheme.softText)
                    if detail.pendingPermissionCount > 0 {
                        ACPMiniChip(text: "\(detail.pendingPermissionCount) approval", icon: "hand.raised", tint: ACPTheme.warn)
                    }
                }
            }
        }
        .padding(.bottom, 14)
        .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
    }

    private var disclosureRow: some View {
        HStack(spacing: 10) {
            ACPTUIButton(title: showsReasoning ? "hide reasoning" : "show reasoning", tone: .thinking) {
                withAnimation(.snappy) {
                    showsReasoning.toggle()
                }
            }

            ACPTUIButton(title: showsContext ? "hide context" : "show context", tone: .status) {
                withAnimation(.snappy) {
                    showsContext.toggle()
                }
            }

            ACPTUIButton(title: showsTrace ? "hide trace" : "show trace", tone: .status) {
                withAnimation(.snappy) {
                    showsTrace.toggle()
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var shortUpdatedAt: String {
        detail.task.updatedDate?.acpShortDate ?? detail.task.updatedAt
    }

    private var answerTone: ACPEventTone {
        detail.task.status == "failed" ? .error : .success
    }

    private var noticeTone: ACPEventTone {
        switch insight.mood {
        case .active:
            return .thinking
        case .waiting:
            return .tool
        case .success:
            return .success
        case .failure:
            return .error
        }
    }
}

private enum ACPChatSide {
    case user
    case agent
}

private struct ACPChatBubble<Content: View>: View {
    let role: String
    let icon: String
    let tone: ACPEventTone
    let side: ACPChatSide
    @ViewBuilder let content: Content

    var body: some View {
        HStack(alignment: .top) {
            if side == .user {
                Spacer(minLength: 34)
            }

            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 8) {
                    Image(systemName: icon)
                        .font(ACPFont.mono(11, weight: .bold))
                    Text(role)
                        .font(ACPFont.mono(12, weight: .bold))
                    Spacer(minLength: 0)
                }
                .foregroundStyle(ACPTheme.color(for: tone))

                content
            }
            .padding(14)
            .frame(maxWidth: 640, alignment: .leading)
            .background(background)
            .overlay(alignment: .top) { Rectangle().fill(ACPTheme.color(for: tone).opacity(0.38)).frame(height: 1) }
            .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line.opacity(0.72)).frame(height: 1) }

            if side == .agent {
                Spacer(minLength: 34)
            }
        }
        .frame(maxWidth: .infinity, alignment: side == .user ? .trailing : .leading)
    }

    private var background: Color {
        side == .user
        ? ACPTheme.color(for: tone).opacity(0.10)
        : ACPTheme.ink.opacity(0.48)
    }
}

private struct ACPChatNotice: View {
    let title: String
    let message: String
    let tone: ACPEventTone

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Text(">")
                .font(ACPFont.mono(13, weight: .bold))
                .foregroundStyle(ACPTheme.color(for: tone))
            VStack(alignment: .leading, spacing: 5) {
                Text(title)
                    .font(ACPFont.mono(12, weight: .bold))
                    .foregroundStyle(ACPTheme.text)
                Text(message)
                    .font(ACPFont.mono(11))
                    .foregroundStyle(ACPTheme.mutedText)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.color(for: tone).opacity(0.08))
        .overlay(alignment: .leading) { Rectangle().fill(ACPTheme.color(for: tone)).frame(width: 2) }
    }
}

private struct ACPChatSystemBlock<Content: View>: View {
    let tone: ACPEventTone
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "gearshape.2")
                Text("system")
            }
            .font(ACPFont.mono(11, weight: .bold))
            .foregroundStyle(ACPTheme.color(for: tone))

            content
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.ink.opacity(0.34))
        .overlay(alignment: .top) { Rectangle().fill(ACPTheme.line.opacity(0.7)).frame(height: 1) }
        .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line.opacity(0.7)).frame(height: 1) }
    }
}

private struct ACPInsightCard: View {
    let detail: ACPTaskDetailState
    let insight: ACPTaskInsight

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 6) {
                    Text("RUN \(detail.task.id.prefix(8))")
                        .font(.caption2.monospaced().weight(.bold))
                        .foregroundStyle(ACPTheme.accent)
                    Text(insight.headline)
                        .font(.system(.title3, design: .rounded, weight: .bold))
                        .foregroundStyle(ACPTheme.text)
                    Text(insight.summary)
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.text.opacity(0.8))
                }
                Spacer()
                ACPStatusPill(status: detail.task.status)
            }

            Text(insight.nextAction)
                .font(.footnote.monospaced())
                .foregroundStyle(ACPTheme.softText)
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(backgroundTint)
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(insight.badges) { badge in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(badge.value)
                                .font(.footnote.monospaced().weight(.bold))
                                .foregroundStyle(ACPTheme.text)
                            Text(badge.label)
                                .font(.caption2)
                                .foregroundStyle(ACPTheme.softText)
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 8)
                        .background(ACPTheme.elevated(for: badge.tone))
                        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                }
            }
        }
    }

    private var backgroundTint: Color {
        switch insight.mood {
        case .active:
            return ACPTheme.accent.opacity(0.15)
        case .waiting:
            return ACPTheme.warn.opacity(0.15)
        case .success:
            return ACPTheme.good.opacity(0.16)
        case .failure:
            return ACPTheme.danger.opacity(0.16)
        }
    }
}

private struct ACPRunContextCard: View {
    let detail: ACPTaskDetailState

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ACPSectionTitle(title: "Run Context", subtitle: detail.statusSummary)
            ACPConversationBubble(role: "User Intent", icon: "person.fill", tone: .status) {
                Text(detail.task.prompt)
                    .font(.body.monospaced())
                    .foregroundStyle(ACPTheme.text)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            VStack(alignment: .leading, spacing: 6) {
                ACPMetaRow(label: "Agent", value: detail.task.agent)
                ACPMetaRow(label: "CWD", value: detail.task.cwd)
                ACPMetaRow(label: "Created", value: detail.task.createdAt)
                ACPMetaRow(label: "Updated", value: detail.task.updatedAt)
                if let reason = detail.lastReason, reason.isEmpty == false {
                    ACPMetaRow(label: "Stop Reason", value: reason)
                }
            }
        }
    }
}

private struct ACPAnswerCard: View {
    let detail: ACPTaskDetailState

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ACPSectionTitle(
                title: "Assistant",
                subtitle: detail.resultText.isEmpty ? "No assistant text yet" : "Live answer from the run"
            )
            ACPConversationBubble(role: "Assistant", icon: "sparkles", tone: detail.task.status == "failed" ? .error : .success) {
                Text(detail.resultText.isEmpty ? detail.answerPlaceholder : detail.resultText)
                    .font(.body)
                    .foregroundStyle(ACPTheme.text)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .textSelection(.enabled)
            }
        }
    }
}

private struct ACPReasoningCard: View {
    let detail: ACPTaskDetailState

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ACPSectionTitle(
                title: "Reasoning",
                subtitle: detail.thinkingText.isEmpty ? "No reasoning trace exposed" : "Provider thought stream"
            )
            ACPConversationBubble(role: "Reasoning", icon: "brain.head.profile", tone: .thinking) {
                Text(detail.thinkingText.isEmpty ? detail.reasoningPlaceholder : detail.thinkingText)
                    .font(.footnote.monospaced())
                    .foregroundStyle(ACPTheme.text.opacity(0.92))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .textSelection(.enabled)
            }
        }
    }
}

private struct ACPActionCenterCard: View {
    let detail: ACPTaskDetailState
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ACPSectionTitle(
                title: "Action Center",
                subtitle: detail.pendingPermissionCount > 0 ? "\(detail.pendingPermissionCount) approval waiting" : "Permission history"
            )

            ForEach(detail.permissionPrompts) { permission in
                VStack(alignment: .leading, spacing: 10) {
                    Text(permission.prompt.title)
                        .font(.footnote.monospaced().weight(.semibold))
                        .foregroundStyle(ACPTheme.warn)

                    Text("这个 Agent 需要你确认一次工具操作。")
                        .font(.caption.monospaced())
                        .foregroundStyle(ACPTheme.softText)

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
                                .tint(option.kind.hasPrefix("reject") ? Color.gray : ACPTheme.warn)
                                .disabled(permission.isSubmitting)
                            }
                        }
                    }

                    if let submitted = permission.submittedOptionID {
                        Text("已提交: \(submitted)")
                            .font(.caption.monospaced())
                            .foregroundStyle(ACPTheme.good)
                    }

                    if let error = permission.errorMessage {
                        Text(error)
                            .font(.caption.monospaced())
                            .foregroundStyle(ACPTheme.danger)
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(ACPTheme.ink.opacity(0.56))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .stroke(ACPTheme.warn.opacity(0.25), lineWidth: 1)
                )
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            }
        }
    }
}

private struct ACPEmptyActionCenterCard: View {
    let detail: ACPTaskDetailState

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ACPSectionTitle(
                title: "Action Center",
                subtitle: "No human approvals required for this run"
            )

            Text(detail.lastReason ?? "当前 Turn 没有等待批准的工具调用，可以直接看结果或底层 trace。")
                .font(.footnote.monospaced())
                .foregroundStyle(ACPTheme.softText)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .background(ACPTheme.ink.opacity(0.56))
                .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
    }
}

private struct ACPTraceCard: View {
    let detail: ACPTaskDetailState
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                ACPSectionTitle(title: "Wire Trace", subtitle: "\(detail.eventCount) low-level events")
                Spacer()
                Button("Clear") {
                    viewModel.clearEventLog(taskID: detail.task.id)
                }
                .buttonStyle(.bordered)
                .tint(.gray)
            }

            VStack(spacing: 8) {
                ForEach(detail.streamPreviewItems) { item in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text("[\(item.timestamp.acpClock)] \(item.channel)")
                                .font(.caption.monospaced())
                                .foregroundStyle(ACPTheme.color(for: item.tone))
                            Spacer()
                            Text(item.title)
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(ACPTheme.text)
                        }

                        Text(item.body)
                            .font(.caption.monospaced())
                            .foregroundStyle(ACPTheme.text.opacity(0.86))
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .textSelection(.enabled)
                    }
                    .padding(10)
                    .background(ACPTheme.ink.opacity(0.56))
                    .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                }
            }
        }
    }
}
