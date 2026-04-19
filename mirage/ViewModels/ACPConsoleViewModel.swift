import Combine
import Foundation

@MainActor
final class ACPConsoleViewModel: ObservableObject {
    enum HealthState: Equatable {
        case idle
        case online
        case error(String)
    }

    struct PermissionState: Identifiable, Equatable {
        let prompt: ACPPermissionPrompt
        var submittedOptionID: String?
        var isSubmitting = false
        var errorMessage: String?

        var id: String { prompt.id }
    }

    struct EventLogItem: Identifiable, Equatable {
        enum Tone: Equatable {
            case status
            case thinking
            case tool
            case success
            case error
        }

        let id = UUID()
        let timestamp: Date
        let kind: String
        let body: String
        let tone: Tone
    }

    struct TaskDetail: Equatable {
        var task: ACPTask
        var outputText = ""
        var thinkingText = ""
        var lastReason: String?
        var permissionPrompts: [PermissionState] = []
        var eventLog: [EventLogItem] = []
        var streamError: String?
        var isStreaming = false

        init(task: ACPTask) {
            self.task = task
        }

        var resultText: String {
            if outputText.isEmpty == false {
                return outputText
            }

            if let result = task.result, result.isEmpty == false {
                return result
            }

            if let error = task.error, error.isEmpty == false {
                return "ERROR: \(error)"
            }

            return ""
        }
    }

    private enum StorageKey {
        static let configuration = "mirage.acp.configuration"
    }

    @Published var configuration: ACPGatewayConfiguration {
        didSet { saveConfiguration() }
    }
    @Published var availableAgents: [String] = []
    @Published var prompt = ""
    @Published var tasks: [ACPTask] = []
    @Published var taskDetails: [String: TaskDetail] = [:]
    @Published var isLoadingAgents = false
    @Published var isSubmitting = false
    @Published var lastErrorMessage: String?
    @Published private(set) var hasLoaded = false
    @Published var selectedTaskID: String?
    @Published var healthState: HealthState = .idle

    private let client: ACPGatewayClient
    private let userDefaults: UserDefaults
    private var streams: [String: Task<Void, Never>] = [:]

    init(userDefaults: UserDefaults = .standard, client: ACPGatewayClient? = nil) {
        self.client = client ?? ACPGatewayClient()
        self.userDefaults = userDefaults
        if let data = userDefaults.data(forKey: StorageKey.configuration),
           let saved = try? JSONDecoder().decode(ACPGatewayConfiguration.self, from: data) {
            configuration = saved
        } else {
            configuration = ACPGatewayConfiguration()
        }
    }

    func loadIfNeeded() async {
        guard hasLoaded == false else { return }
        hasLoaded = true
        await refreshHealth()
        await refreshAgents()
    }

    func refreshHealth() async {
        do {
            let health = try await client.fetchHealth(config: configuration)
            healthState = health.status == "ok" ? .online : .error(health.status)
        } catch {
            healthState = .error(readableMessage(for: error))
        }
    }

    func refreshAgents() async {
        isLoadingAgents = true
        defer { isLoadingAgents = false }

        do {
            let agents = try await client.fetchAgents(config: configuration)
            availableAgents = agents
            if agents.contains(configuration.selectedAgent) == false {
                configuration.selectedAgent = agents.first ?? ""
            }
            lastErrorMessage = nil
        } catch {
            availableAgents = []
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func submitPrompt() async {
        let trimmedPrompt = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmedPrompt.isEmpty == false else {
            lastErrorMessage = "请输入 Prompt"
            return
        }

        guard configuration.selectedAgent.isEmpty == false else {
            lastErrorMessage = "请先拉取并选择 Agent"
            return
        }

        isSubmitting = true
        defer { isSubmitting = false }

        do {
            let task = try await client.createTask(config: configuration, prompt: trimmedPrompt)
            upsert(task)
            selectedTaskID = task.id
            prompt = ""
            lastErrorMessage = nil
            startStreaming(taskID: task.id)
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func refreshTask(taskID: String) async {
        do {
            let task = try await client.fetchTask(id: taskID, config: configuration)
            upsert(task)
            if selectedTaskID == nil {
                selectedTaskID = task.id
            }
            if task.status == "pending" || task.status == "running" {
                startStreaming(taskID: taskID)
            }
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func approve(optionID: String, promptID: String, taskID: String) async {
        guard var detail = taskDetails[taskID],
              let index = detail.permissionPrompts.firstIndex(where: { $0.id == promptID }) else {
            return
        }

        detail.permissionPrompts[index].isSubmitting = true
        detail.permissionPrompts[index].errorMessage = nil
        taskDetails[taskID] = detail

        do {
            try await client.approve(
                taskID: taskID,
                toolCallID: detail.permissionPrompts[index].prompt.toolCallId,
                optionID: optionID,
                config: configuration
            )
            detail.permissionPrompts[index].isSubmitting = false
            detail.permissionPrompts[index].submittedOptionID = optionID
            taskDetails[taskID] = detail
            lastErrorMessage = nil
        } catch {
            detail.permissionPrompts[index].isSubmitting = false
            detail.permissionPrompts[index].errorMessage = readableMessage(for: error)
            taskDetails[taskID] = detail
        }
    }

    func detail(for task: ACPTask) -> TaskDetail {
        if let detail = taskDetails[task.id] {
            return detail
        }
        return TaskDetail(task: task)
    }

    var selectedDetail: TaskDetail? {
        guard let taskID = selectedTaskID ?? tasks.first?.id else {
            return nil
        }
        return detailFromStore(taskID: taskID)
    }

    func isSelectedAgent(_ agent: String) -> Bool {
        configuration.selectedAgent == agent
    }

    func selectAgent(_ agent: String) {
        configuration.selectedAgent = agent
    }

    func selectTask(_ taskID: String) {
        selectedTaskID = taskID
    }

    func clearEventLog(taskID: String) {
        guard var detail = taskDetails[taskID] else { return }
        detail.eventLog.removeAll()
        taskDetails[taskID] = detail
    }

    func clearError() {
        lastErrorMessage = nil
    }

    private func startStreaming(taskID: String) {
        guard streams[taskID] == nil else { return }

        var detail = detailFromStore(taskID: taskID) ?? TaskDetail(
            task: ACPTask(
                id: taskID,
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
                for try await frame in client.streamTask(id: taskID, config: config) {
                    await handle(frame: frame, taskID: taskID)
                }
                await refreshTask(taskID: taskID)
            } catch is CancellationError {
            } catch {
                await markStreamError(readableMessage(for: error), taskID: taskID)
            }
        }
    }

    private func handle(frame: ACPStreamFrame, taskID: String) async {
        switch frame {
        case .status(let task):
            upsert(task)
            appendEventLog(
                taskID: taskID,
                kind: "status",
                body: prettyPayload(task) ?? task.status,
                tone: task.status == "completed" ? .success : (task.status == "failed" ? .error : .status)
            )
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
        case "text_end":
            detail.outputText += event.content ?? ""
        case "thinking_delta":
            detail.thinkingText += event.delta ?? ""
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
            kind: "event",
            body: prettyPayload(event) ?? event.type,
            tone: tone(for: event)
        )
    }

    private func apply(prompt: ACPPermissionPrompt, taskID: String) {
        guard var detail = detailFromStore(taskID: taskID) else {
            return
        }

        if detail.permissionPrompts.contains(where: { $0.id == prompt.id }) == false {
            detail.permissionPrompts.insert(PermissionState(prompt: prompt), at: 0)
        }

        taskDetails[taskID] = detail
        appendEventLog(
            taskID: taskID,
            kind: "permission",
            body: prettyPayload(prompt) ?? prompt.title,
            tone: .tool
        )
    }

    private func upsert(_ task: ACPTask) {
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
            taskDetails[task.id] = TaskDetail(task: task)
        }
    }

    private func detailFromStore(taskID: String) -> TaskDetail? {
        if let detail = taskDetails[taskID] {
            return detail
        }

        guard let task = tasks.first(where: { $0.id == taskID }) else {
            return nil
        }

        return TaskDetail(task: task)
    }

    private func markStreamError(_ message: String, taskID: String) {
        guard var detail = taskDetails[taskID] else { return }
        detail.streamError = message
        detail.isStreaming = false
        taskDetails[taskID] = detail
        appendEventLog(taskID: taskID, kind: "error", body: message, tone: .error)
    }

    private func appendEventLog(taskID: String, kind: String, body: String, tone: EventLogItem.Tone) {
        guard var detail = detailFromStore(taskID: taskID) else { return }
        detail.eventLog.append(EventLogItem(timestamp: Date(), kind: kind, body: body, tone: tone))
        if detail.eventLog.count > 300 {
            detail.eventLog.removeFirst(detail.eventLog.count - 300)
        }
        taskDetails[taskID] = detail
    }

    private func tone(for event: ACPStreamEvent) -> EventLogItem.Tone {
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

    private func prettyPayload<T: Encodable>(_ value: T) -> String? {
        guard let data = try? JSONEncoder.pretty.encode(value),
              let text = String(data: data, encoding: .utf8) else {
            return nil
        }
        return text
    }

    private func saveConfiguration() {
        guard let data = try? JSONEncoder().encode(configuration) else { return }
        userDefaults.set(data, forKey: StorageKey.configuration)
    }

    private func readableMessage(for error: Error) -> String {
        if let message = (error as? LocalizedError)?.errorDescription, message.isEmpty == false {
            return message
        }

        return error.localizedDescription
    }
}
