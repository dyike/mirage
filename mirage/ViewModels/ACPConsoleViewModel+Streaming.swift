import Foundation

extension ACPConsoleViewModel {
    func startStreaming(taskID: String) {
        guard streams[taskID] == nil else { return }

        var detail = detailFromStore(taskID: taskID) ?? ACPTaskDetailState(
            task: ACPTask(
                id: taskID,
                sessionId: "",
                agent: configuration.selectedAgent,
                prompt: "",
                cwd: configuration.trimmedCWD,
                status: "running",
                result: nil,
                error: nil,
                createdAt: "",
                updatedAt: ""
            )
        )
        detail.isStreaming = true
        detail.streamError = nil
        taskDetails[taskID] = detail

        let config = configuration
        streams[taskID] = Task { [weak self] in
            guard let self else { return }

            defer {
                Task { @MainActor [weak self] in
                    guard let self else { return }
                    self.streams[taskID] = nil
                    if var current = self.taskDetails[taskID] {
                        current.isStreaming = false
                        self.taskDetails[taskID] = current
                    }
                }
            }

            do {
                for try await frame in service.streamTask(id: taskID, config: config) {
                    await handle(frame: frame, taskID: taskID)
                }
                await refreshTask(taskID: taskID)
            } catch is CancellationError {
            } catch {
                markStreamError(readableMessage(for: error), taskID: taskID)
            }
        }
    }

    private func handle(frame: ACPStreamFrame, taskID: String) async {
        switch frame {
        case .status(let task):
            upsert(task)
            appendEventLog(
                taskID: taskID,
                channel: "status",
                title: "Status changed to \(task.status.localizedTaskStatus)",
                body: prettyPayload(task) ?? task.status,
                tone: statusTone(task.status)
            )
            increment(taskID: taskID) { $0.statusFrameCount += 1 }
        case .event(let event):
            apply(event: event, taskID: taskID)
        case .permission(let prompt):
            apply(prompt: prompt, taskID: taskID)
        }
    }

    private func apply(event: ACPStreamEvent, taskID: String) {
        guard var detail = detailFromStore(taskID: taskID) else {
            return
        }

        switch event.type {
        case "text_delta":
            detail.outputText += event.delta ?? ""
            detail.textChunkCount += 1
        case "text_end":
            detail.outputText += event.content ?? ""
        case "thinking_delta":
            detail.thinkingText += event.delta ?? ""
            detail.thinkingChunkCount += 1
        case "thinking_end":
            detail.thinkingText += event.content ?? ""
        case "done":
            detail.lastReason = event.reason
        case "error":
            detail.streamError = event.error ?? "未知错误"
        default:
            break
        }

        taskDetails[taskID] = detail
        appendEventLog(
            taskID: taskID,
            channel: "event",
            title: eventSummary(for: event),
            body: prettyPayload(event) ?? event.type,
            tone: tone(for: event)
        )
    }

    private func apply(prompt: ACPPermissionPrompt, taskID: String) {
        guard var detail = detailFromStore(taskID: taskID) else {
            return
        }

        if detail.permissionPrompts.contains(where: { $0.id == prompt.id }) == false {
            detail.permissionPrompts.insert(ACPPermissionState(prompt: prompt), at: 0)
            detail.permissionRequestCount += 1
        }

        taskDetails[taskID] = detail
        appendEventLog(
            taskID: taskID,
            channel: "permission",
            title: "Permission requested",
            body: prettyPayload(prompt) ?? prompt.title,
            tone: .tool
        )
    }

    func upsert(_ task: ACPTask) {
        if let index = tasks.firstIndex(where: { $0.id == task.id }) {
            tasks[index] = task
        } else {
            tasks.insert(task, at: 0)
        }

        if selectedTaskID == nil {
            selectedTaskID = task.id
        }

        tasks.sort { lhs, rhs in
            switch (lhs.updatedDate, rhs.updatedDate) {
            case let (left?, right?):
                return left > right
            case (_?, nil):
                return true
            case (nil, _?):
                return false
            default:
                return lhs.id > rhs.id
            }
        }

        if var detail = taskDetails[task.id] {
            detail.task = task
            taskDetails[task.id] = detail
        } else {
            taskDetails[task.id] = ACPTaskDetailState(task: task)
        }
    }

    private func markStreamError(_ message: String, taskID: String) {
        guard var detail = taskDetails[taskID] else { return }
        detail.streamError = message
        detail.isStreaming = false
        taskDetails[taskID] = detail
        appendEventLog(
            taskID: taskID,
            channel: "error",
            title: "Stream error",
            body: message,
            tone: .error
        )
    }

    private func appendEventLog(taskID: String, channel: String, title: String, body: String, tone: ACPEventTone) {
        guard var detail = detailFromStore(taskID: taskID) else { return }
        detail.eventLog.append(
            ACPEventLogItem(
                timestamp: Date(),
                channel: channel,
                title: title,
                body: body,
                tone: tone
            )
        )
        if detail.eventLog.count > 300 {
            detail.eventLog.removeFirst(detail.eventLog.count - 300)
        }
        taskDetails[taskID] = detail
    }

    private func increment(taskID: String, mutation: (inout ACPTaskDetailState) -> Void) {
        guard var detail = taskDetails[taskID] else { return }
        mutation(&detail)
        taskDetails[taskID] = detail
    }

    private func eventSummary(for event: ACPStreamEvent) -> String {
        switch event.type {
        case "text_delta":
            return "Assistant streamed new text"
        case "thinking_delta":
            return "Model emitted a reasoning update"
        case "done":
            return "Run completed with reason: \(event.reason ?? "end_turn")"
        case "error":
            return "Provider reported an error"
        default:
            return event.type
        }
    }

    private func tone(for event: ACPStreamEvent) -> ACPEventTone {
        switch event.type {
        case "thinking_delta", "thinking_end", "thinking_start":
            return .thinking
        case "toolcall_start", "toolcall_delta", "toolcall_end":
            return .tool
        case "done":
            return .success
        case "error":
            return .error
        default:
            return .status
        }
    }

    private func statusTone(_ status: String) -> ACPEventTone {
        switch status {
        case "completed":
            return .success
        case "failed", "cancelled":
            return .error
        default:
            return .status
        }
    }

    private func prettyPayload<T: Encodable>(_ value: T) -> String? {
        guard let data = try? JSONEncoder.pretty.encode(value),
              let text = String(data: data, encoding: .utf8) else {
            return nil
        }
        return text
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
