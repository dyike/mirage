import Combine
import Foundation

@MainActor
final class ACPConsoleViewModel: ObservableObject {
    private enum StorageKey {
        static let configuration = "mirage.acp.configuration"
    }

    @Published var configuration: ACPGatewayConfiguration {
        didSet { saveConfiguration() }
    }
    @Published var availableAgents: [String] = []
    @Published var prompt = ""
    @Published var tasks: [ACPTask] = []
    @Published var taskDetails: [String: ACPTaskDetailState] = [:]
    @Published var isLoadingAgents = false
    @Published var isSubmitting = false
    @Published var lastErrorMessage: String?
    @Published private(set) var hasLoaded = false
    @Published var selectedTaskID: String?
    @Published var healthState: ACPHealthState = .idle

    let service: any ACPGatewayServicing
    private let userDefaults: UserDefaults
    var streams: [String: Task<Void, Never>] = [:]

    init(userDefaults: UserDefaults = .standard, service: (any ACPGatewayServicing)? = nil) {
        self.service = service ?? ACPGatewayClient()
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
        await refreshTasks()
    }

    func refreshHealth() async {
        do {
            let health = try await service.fetchHealth(config: configuration)
            healthState = health.status == "ok" ? .online : .error(health.status)
        } catch {
            healthState = .error(readableMessage(for: error))
        }
    }

    func refreshAgents() async {
        isLoadingAgents = true
        defer { isLoadingAgents = false }

        do {
            let agents = try await service.fetchAgents(config: configuration)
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

    func refreshTasks() async {
        do {
            let fetchedTasks = try await service.fetchTasks(config: configuration)
            tasks = fetchedTasks
            for task in fetchedTasks {
                if var detail = taskDetails[task.id] {
                    detail.task = task
                    taskDetails[task.id] = detail
                } else {
                    taskDetails[task.id] = ACPTaskDetailState(task: task)
                }

                if task.status == "pending" || task.status == "running" {
                    startStreaming(taskID: task.id)
                }
            }

            if selectedTaskID == nil {
                selectedTaskID = fetchedTasks.first?.id
            }
            lastErrorMessage = nil
        } catch {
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
            let task = try await service.createTask(config: configuration, prompt: trimmedPrompt)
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
            let task = try await service.fetchTask(id: taskID, config: configuration)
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
            try await service.approve(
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

    func detail(for task: ACPTask) -> ACPTaskDetailState {
        if let detail = taskDetails[task.id] {
            return detail
        }
        return ACPTaskDetailState(task: task)
    }

    var selectedDetail: ACPTaskDetailState? {
        guard let taskID = selectedTaskID ?? tasks.first?.id else {
            return nil
        }
        return detailFromStore(taskID: taskID)
    }

    func selectAgent(_ agent: String) {
        configuration.selectedAgent = agent
    }

    func isSelectedAgent(_ agent: String) -> Bool {
        configuration.selectedAgent == agent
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

    func detailFromStore(taskID: String) -> ACPTaskDetailState? {
        if let detail = taskDetails[taskID] {
            return detail
        }

        guard let task = tasks.first(where: { $0.id == taskID }) else {
            return nil
        }

        return ACPTaskDetailState(task: task)
    }

    fileprivate func saveConfiguration() {
        guard let data = try? JSONEncoder().encode(configuration) else { return }
        userDefaults.set(data, forKey: StorageKey.configuration)
    }

    func readableMessage(for error: Error) -> String {
        if let message = (error as? LocalizedError)?.errorDescription, message.isEmpty == false {
            return message
        }

        return error.localizedDescription
    }
}
