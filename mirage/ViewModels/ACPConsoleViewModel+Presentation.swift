import Foundation

extension ACPConsoleViewModel {
    func insight(for detail: ACPTaskDetailState) -> ACPTaskInsight {
        ACPTaskInsightBuilder.build(detail: detail)
    }
}

extension ACPTaskDetailState {
    var answerPlaceholder: String {
        switch task.status {
        case "pending":
            return "Turn 已经提交到 gateway，正在等待 worker 会话接单。"
        case "running":
            return "助手还没有产出最终文本，可能正在思考、调用工具，或者等待下一段流式输出。"
        case "completed":
            return "Turn 已完成，但没有捕获到 assistant 文本。"
        case "failed":
            return streamError ?? task.error ?? "Turn 失败，没有可展示的 assistant 文本。"
        default:
            return "暂无内容。"
        }
    }

    var reasoningPlaceholder: String {
        task.status == "running"
        ? "还没有 reasoning trace，模型可能正在等待上游 provider 的第一段 thought delta。"
        : "这次运行没有暴露 reasoning trace。"
    }

    var streamPreviewItems: [ACPEventLogItem] {
        Array(eventLog.suffix(18))
    }
}
