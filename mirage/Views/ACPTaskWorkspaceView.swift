import SwiftUI

struct ACPTaskWorkspaceView: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    @State private var selectedTab: ACPWorkspaceTab = .overview

    var body: some View {
        ACPModulePanel(module: .workspace) {
            if let detail = viewModel.selectedDetail {
                let insight = viewModel.insight(for: detail)

                VStack(spacing: 14) {
                    ACPWorkspaceTabRail(tabs: ACPWorkspaceTab.allCases, selectedTab: $selectedTab)
                    tabContent(detail: detail, insight: insight)
                }
                .task(id: detail.task.id) {
                    await viewModel.refreshTask(taskID: detail.task.id)
                }
                .onChange(of: detail.task.id) { _, _ in
                    selectedTab = .overview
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

    @ViewBuilder
    private func tabContent(detail: ACPTaskDetailState, insight: ACPTaskInsight) -> some View {
        switch selectedTab {
        case .overview:
            ACPModulePanel(module: .context) {
                VStack(spacing: 14) {
                    ACPInsightCard(detail: detail, insight: insight)
                    ACPRunContextCard(detail: detail)
                }
            }
        case .answer:
            ACPModulePanel(module: .conversation) {
                ACPAnswerCard(detail: detail)
            }
        case .reasoning:
            ACPModulePanel(module: .conversation) {
                ACPReasoningCard(detail: detail)
            }
        case .actions:
            ACPModulePanel(module: .actionCenter) {
                if detail.permissionPrompts.isEmpty {
                    ACPEmptyActionCenterCard(detail: detail)
                } else {
                    ACPActionCenterCard(detail: detail, viewModel: viewModel)
                }
            }
        case .trace:
            ACPModulePanel(module: .trace) {
                ACPTraceCard(detail: detail, viewModel: viewModel)
            }
        }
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

            Text(detail.lastReason ?? "当前任务没有等待批准的工具调用，可以直接看结果或底层 trace。")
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
