import Foundation

struct ACPTaskInsight: Equatable {
    struct Badge: Identifiable, Equatable {
        let id = UUID()
        let label: String
        let value: String
        let tone: ACPEventTone
    }

    enum Mood: Equatable {
        case active
        case waiting
        case success
        case failure
    }

    let headline: String
    let summary: String
    let nextAction: String
    let mood: Mood
    let badges: [Badge]
}

enum ACPTaskInsightBuilder {
    static func build(detail: ACPTaskDetailState) -> ACPTaskInsight {
        let badges = [
            ACPTaskInsight.Badge(label: "Status", value: detail.task.status.localizedTaskStatus, tone: badgeTone(for: detail)),
            ACPTaskInsight.Badge(label: "Tokens", value: "\(detail.textChunkCount)", tone: .status),
            ACPTaskInsight.Badge(label: "Thoughts", value: "\(detail.thinkingChunkCount)", tone: .thinking),
            ACPTaskInsight.Badge(label: "Approvals", value: "\(detail.pendingPermissionCount)", tone: detail.pendingPermissionCount > 0 ? .tool : .status),
            ACPTaskInsight.Badge(label: "Events", value: "\(detail.eventCount)", tone: .status)
        ]

        if detail.pendingPermissionCount > 0 {
            return ACPTaskInsight(
                headline: "Agent needs a human decision",
                summary: "The run is paused on a tool permission request. Review the action center below before the agent can continue.",
                nextAction: "Inspect the requested tool call and choose the appropriate allow or reject option.",
                mood: .waiting,
                badges: badges
            )
        }

        switch detail.task.status {
        case "pending":
            return ACPTaskInsight(
                headline: "Task is queued on the gateway",
                summary: "The prompt was accepted and is waiting for the worker session to pick it up.",
                nextAction: "Keep this pane open. The first `status=running` frame should arrive once the agent starts.",
                mood: .waiting,
                badges: badges
            )
        case "running":
            if detail.outputText.isEmpty == false {
                return ACPTaskInsight(
                    headline: "Agent is actively responding",
                    summary: "Assistant output is already streaming. The answer card below will continue growing as new text deltas arrive.",
                    nextAction: "Watch the answer and reasoning sections together to see whether the agent is converging on the right solution.",
                    mood: .active,
                    badges: badges
                )
            }

            if detail.thinkingText.isEmpty == false {
                return ACPTaskInsight(
                    headline: "Agent is still reasoning",
                    summary: "The model is producing internal thought traces but has not emitted final assistant text yet.",
                    nextAction: "Wait for the first assistant text delta, or inspect the wire trace if the run looks stalled.",
                    mood: .active,
                    badges: badges
                )
            }

            return ACPTaskInsight(
                headline: "Agent is gathering context",
                summary: "The run has started, but there is no visible output yet. This usually means the model is planning or the provider is warming up.",
                nextAction: "If this state persists too long, inspect the raw event stream and verify the gateway session is healthy.",
                mood: .active,
                badges: badges
            )
        case "completed":
            return ACPTaskInsight(
                headline: "Run completed successfully",
                summary: completedSummary(detail: detail),
                nextAction: "Review the answer, then scan the reasoning and trace sections if you want to understand how the model arrived there.",
                mood: .success,
                badges: badges
            )
        case "failed":
            return ACPTaskInsight(
                headline: "Run stopped with an error",
                summary: detail.task.error ?? detail.streamError ?? "The gateway marked this task as failed.",
                nextAction: "Check the error, permission history, and raw trace. Retry after fixing auth, cwd, or provider-side issues.",
                mood: .failure,
                badges: badges
            )
        default:
            return ACPTaskInsight(
                headline: detail.task.status,
                summary: detail.statusSummary,
                nextAction: "Inspect the trace below for more detail.",
                mood: .active,
                badges: badges
            )
        }
    }

    private static func completedSummary(detail: ACPTaskDetailState) -> String {
        let preview = detail.resultText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard preview.isEmpty == false else {
            return "The agent reached a terminal success state, but no assistant text was captured in the response body."
        }

        if preview.count <= 160 {
            return preview
        }

        return String(preview.prefix(157)) + "..."
    }

    private static func badgeTone(for detail: ACPTaskDetailState) -> ACPEventTone {
        switch detail.task.status {
        case "completed":
            return .success
        case "failed":
            return .error
        default:
            return .status
        }
    }
}

private extension String {
    var localizedTaskStatus: String {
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
}
