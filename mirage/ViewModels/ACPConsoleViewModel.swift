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
    @Published var gatewayInfo: ACPGatewayInfo?
    @Published var systemInfo: ACPSystemInfo?
    @Published var agentDetails: [ACPAgentDetail] = []
    @Published var projects: [ACPProject] = []
    @Published var sessions: [ACPSession] = []
    @Published var fileBrowser: ACPFilesResponse?
    @Published var availableAgents: [String] = []
    @Published var prompt = ""
    @Published var tasks: [ACPTask] = []
    @Published var taskDetails: [String: ACPTaskDetailState] = [:]
    @Published var isLoadingAgents = false
    @Published var isSubmitting = false
    @Published var lastErrorMessage: String?
    @Published var agentsRefreshErrorMessage: String?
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
        await refreshGatewayInfo()
        await refreshSystemInfo()
        await refreshAgents(showsError: false)
        await refreshProjects()
        await refreshSessions()
        await refreshTasks(showsError: false)
    }

    func refreshHealth() async {
        do {
            let health = try await service.fetchHealth(config: configuration)
            healthState = health.status == "ok" ? .online : .error(health.status)
        } catch {
            healthState = .error(readableMessage(for: error))
        }
    }

    func refreshAgents(showsError: Bool = true) async {
        isLoadingAgents = true
        defer { isLoadingAgents = false }

        do {
            let details = try await service.fetchAgentDetails(config: configuration)
            agentDetails = details
            availableAgents = details.map(\.id)
            if availableAgents.contains(configuration.selectedAgent) == false {
                configuration.selectedAgent = availableAgents.first ?? ""
            }
            agentsRefreshErrorMessage = nil
            lastErrorMessage = nil
        } catch {
            if case .error = healthState {
                agentDetails = []
                availableAgents = []
                if configuration.selectedAgent.isEmpty == false {
                    configuration.selectedAgent = ""
                }
            }
            agentsRefreshErrorMessage = readableMessage(for: error)
            if showsError {
                lastErrorMessage = agentsRefreshErrorMessage
            }
        }
    }

    func refreshGatewayInfo() async {
        do {
            gatewayInfo = try await service.fetchGatewayInfo(config: configuration)
            lastErrorMessage = nil
        } catch {
            gatewayInfo = nil
        }
    }

    func refreshSystemInfo() async {
        do {
            systemInfo = try await service.fetchSystemInfo(config: configuration)
            lastErrorMessage = nil
        } catch {
            systemInfo = nil
        }
    }

    func refreshTasks(showsError: Bool = true) async {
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
            if showsError {
                lastErrorMessage = readableMessage(for: error)
            }
        }
    }

    func refreshProjects() async {
        do {
            projects = try await service.fetchProjects(config: configuration)
            lastErrorMessage = nil
        } catch {
            projects = []
        }
    }

    func createProject(name: String, path: String) async {
        let trimmedPath = path.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmedPath.isEmpty == false else {
            lastErrorMessage = "请输入项目路径"
            return
        }

        let trimmedName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        do {
            let project = try await service.createProject(
                ACPProjectRequest(
                    name: trimmedName.isEmpty ? URL(fileURLWithPath: trimmedPath).lastPathComponent : trimmedName,
                    path: trimmedPath
                ),
                config: configuration
            )
            projects.insert(project, at: 0)
            configuration.cwd = project.path
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func deleteProject(_ projectID: String) async {
        do {
            try await service.deleteProject(id: projectID, config: configuration)
            projects.removeAll { $0.id == projectID }
            if sessions.contains(where: { $0.projectId == projectID }) {
                await refreshSessions()
                await refreshTasks()
            }
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func refreshSessions(projectID: String? = nil) async {
        do {
            sessions = try await service.fetchSessions(projectID: projectID, config: configuration)
            lastErrorMessage = nil
        } catch {
            sessions = []
        }
    }

    func deleteSession(_ sessionID: String) async {
        do {
            try await service.deleteSession(id: sessionID, config: configuration)
            sessions.removeAll { $0.id == sessionID }
            tasks.removeAll { $0.sessionId == sessionID }
            if selectedTaskID.flatMap({ selectedID in tasks.first(where: { $0.id == selectedID }) }) == nil {
                selectedTaskID = tasks.first?.id
            }
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func cancelSession(_ sessionID: String) async {
        do {
            _ = try await service.cancelSession(id: sessionID, config: configuration)
            await refreshSessions()
            await refreshTasks()
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func addAgent(_ request: ACPAgentRequest) async {
        do {
            let agent = try await service.addAgent(request, config: configuration)
            upsertAgent(agent)
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func updateAgent(id: String, request: ACPAgentRequest) async {
        do {
            let agent = try await service.updateAgent(id: id, request: request, config: configuration)
            upsertAgent(agent)
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func deleteAgent(_ agentID: String) async {
        do {
            try await service.deleteAgent(id: agentID, config: configuration)
            agentDetails.removeAll { $0.id == agentID }
            availableAgents.removeAll { $0 == agentID }
            if configuration.selectedAgent == agentID {
                configuration.selectedAgent = availableAgents.first ?? ""
            }
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func restartAgent(_ agentID: String) async {
        do {
            _ = try await service.restartAgent(id: agentID, config: configuration)
            await refreshAgents()
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func browse(path: String? = nil, dirsOnly: Bool = true) async {
        do {
            fileBrowser = try await service.browse(path: path, dirsOnly: dirsOnly, config: configuration)
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func fetchProjectFiles(projectID: String, path: String = "") async {
        do {
            fileBrowser = try await service.fetchProjectFiles(projectID: projectID, path: path, config: configuration)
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
            await refreshAgents()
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

    func cancelTask(_ taskID: String) async {
        do {
            _ = try await service.cancelTask(taskID: taskID, config: configuration)
            await refreshTask(taskID: taskID)
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
    }

    func refreshTaskEvents(taskID: String) async {
        do {
            let events = try await service.fetchTaskEvents(taskID: taskID, config: configuration)
            guard var detail = detailFromStore(taskID: taskID) else { return }
            detail.eventLog = events.compactMap { event in
                ACPEventLogItem(
                    timestamp: event.date ?? Date(),
                    channel: event.type,
                    title: event.type,
                    body: event.data.prettyPrinted,
                    tone: tone(forBufferedEventType: event.type)
                )
            }
            taskDetails[taskID] = detail
            lastErrorMessage = nil
        } catch {
            lastErrorMessage = readableMessage(for: error)
        }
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

    private func tone(forBufferedEventType type: String) -> ACPEventTone {
        switch type {
        case "permission":
            return .tool
        case "status":
            return .status
        case "event":
            return .thinking
        default:
            return .status
        }
    }

    private func upsertAgent(_ agent: ACPAgentDetail) {
        if let index = agentDetails.firstIndex(where: { $0.id == agent.id }) {
            agentDetails[index] = agent
        } else {
            agentDetails.append(agent)
        }
        availableAgents = agentDetails.map(\.id)
        if configuration.selectedAgent.isEmpty {
            configuration.selectedAgent = agent.id
        }
    }
}
