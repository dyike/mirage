import Foundation

struct ACPGatewayClient: ACPGatewayServicing {
    private let session: URLSession

    init(session: URLSession = .shared) {
        self.session = session
    }

    func fetchHealth(config: ACPGatewayConfiguration) async throws -> ACPHealthResponse {
        try await get("/healthz", config: config, requiresAuth: false)
    }

    func fetchGatewayInfo(config: ACPGatewayConfiguration) async throws -> ACPGatewayInfo {
        try await get("/api/info", config: config)
    }

    func fetchSystemInfo(config: ACPGatewayConfiguration) async throws -> ACPSystemInfo {
        try await get("/api/system", config: config)
    }

    func fetchAgentDetails(config: ACPGatewayConfiguration) async throws -> [ACPAgentDetail] {
        let response: ACPAgentsResponse = try await get("/api/agents", config: config)
        return response.agents
    }

    func fetchAgents(config: ACPGatewayConfiguration) async throws -> [String] {
        try await fetchAgentDetails(config: config).map(\.id)
    }

    func fetchAgent(id: String, config: ACPGatewayConfiguration) async throws -> ACPAgentDetail {
        try await get("/api/agents/\(id)", config: config)
    }

    func addAgent(_ agent: ACPAgentRequest, config: ACPGatewayConfiguration) async throws -> ACPAgentDetail {
        try await send("/api/agents", method: "POST", body: agent, config: config)
    }

    func updateAgent(id: String, request: ACPAgentRequest, config: ACPGatewayConfiguration) async throws -> ACPAgentDetail {
        try await send("/api/agents/\(id)", method: "PUT", body: request, config: config)
    }

    func deleteAgent(id: String, config: ACPGatewayConfiguration) async throws {
        try await sendWithoutBody("/api/agents/\(id)", method: "DELETE", config: config)
    }

    func restartAgent(id: String, config: ACPGatewayConfiguration) async throws -> ACPStatusResponse {
        try await sendEmpty("/api/agents/\(id)/restart", method: "POST", config: config)
    }

    func fetchWorkdir(config: ACPGatewayConfiguration) async throws -> String {
        let response: ACPWorkdirResponse = try await get("/api/workdir", config: config)
        return response.workdir
    }

    func fetchFiles(path: String = "", config: ACPGatewayConfiguration) async throws -> ACPFilesResponse {
        try await get(
            "/api/files",
            config: config,
            queryItems: [URLQueryItem(name: "path", value: path)]
        )
    }

    func browse(path: String? = nil, dirsOnly: Bool = false, config: ACPGatewayConfiguration) async throws -> ACPFilesResponse {
        var queryItems: [URLQueryItem] = []
        if let path, path.isEmpty == false {
            queryItems.append(URLQueryItem(name: "path", value: path))
        }
        if dirsOnly {
            queryItems.append(URLQueryItem(name: "dirs", value: "true"))
        }
        return try await get("/api/browse", config: config, queryItems: queryItems)
    }

    func fetchProjects(config: ACPGatewayConfiguration) async throws -> [ACPProject] {
        let response: ACPProjectsResponse = try await get("/api/projects", config: config)
        return response.projects
    }

    func createProject(_ request: ACPProjectRequest, config: ACPGatewayConfiguration) async throws -> ACPProject {
        try await send("/api/projects", method: "POST", body: request, config: config)
    }

    func fetchProject(id: String, config: ACPGatewayConfiguration) async throws -> ACPProject {
        try await get("/api/projects/\(id)", config: config)
    }

    func deleteProject(id: String, config: ACPGatewayConfiguration) async throws {
        try await sendWithoutBody("/api/projects/\(id)", method: "DELETE", config: config)
    }

    func fetchProjectFiles(projectID: String, path: String = "", config: ACPGatewayConfiguration) async throws -> ACPFilesResponse {
        try await get(
            "/api/projects/\(projectID)/files",
            config: config,
            queryItems: [URLQueryItem(name: "path", value: path)]
        )
    }

    func fetchSessions(projectID: String? = nil, config: ACPGatewayConfiguration) async throws -> [ACPSession] {
        let queryItems = projectID.map { [URLQueryItem(name: "projectId", value: $0)] } ?? []
        let response: ACPSessionsResponse = try await get("/api/sessions", config: config, queryItems: queryItems)
        return response.sessions
    }

    func createSession(_ request: ACPSessionRequest, config: ACPGatewayConfiguration) async throws -> ACPSession {
        try await send("/api/sessions", method: "POST", body: request, config: config)
    }

    func fetchSessionDetail(id: String, config: ACPGatewayConfiguration) async throws -> ACPSessionDetail {
        try await get("/api/sessions/\(id)", config: config)
    }

    func deleteSession(id: String, config: ACPGatewayConfiguration) async throws {
        try await sendWithoutBody("/api/sessions/\(id)", method: "DELETE", config: config)
    }

    func cancelSession(id: String, config: ACPGatewayConfiguration) async throws -> ACPStatusResponse {
        try await sendEmpty("/api/sessions/\(id)/cancel", method: "POST", config: config)
    }

    func fetchTurns(filter: ACPTurnFilter, config: ACPGatewayConfiguration) async throws -> [ACPTask] {
        let response: ACPTurnsResponse = try await get("/api/turns", config: config, queryItems: filter.queryItems)
        return response.turns
    }

    func fetchTasks(config: ACPGatewayConfiguration) async throws -> [ACPTask] {
        do {
            return try await fetchTurns(filter: ACPTurnFilter(limit: 100), config: config)
        } catch {
            let sessions = try await fetchSessions(config: config).sorted(by: sortSessionByUpdate)
            var turns: [ACPTask] = []
            for acpSession in sessions {
                let detail = try await fetchSessionDetail(id: acpSession.id, config: config)
                turns.append(contentsOf: detail.turns)
            }
            return sortedTurns(turns)
        }
    }

    func createTask(config: ACPGatewayConfiguration, prompt: String) async throws -> ACPTask {
        let project = try await resolveProject(config: config)
        let acpSession = try await resolveSession(project: project, prompt: prompt, config: config)
        return try await send(
            "/api/sessions/\(acpSession.id)/turns",
            method: "POST",
            body: ACPTurnRequest(prompt: prompt),
            config: config
        )
    }

    func fetchTask(id: String, config: ACPGatewayConfiguration) async throws -> ACPTask {
        let turns = try await fetchTurns(filter: ACPTurnFilter(limit: 200), config: config)
        if let turn = turns.first(where: { $0.id == id }) {
            return turn
        }

        let (_, turn) = try await findTurn(id: id, config: config)
        return turn
    }

    func approve(taskID: String, toolCallID: String, optionID: String, config: ACPGatewayConfiguration) async throws {
        let (sessionID, _) = try await findTurn(id: taskID, config: config)
        let _: ACPStatusResponse = try await send(
            "/api/sessions/\(sessionID)/turns/\(taskID)/approve",
            method: "POST",
            body: ACPApproveRequest(toolCallId: toolCallID, optionId: optionID),
            config: config
        )
    }

    func cancelTask(taskID: String, config: ACPGatewayConfiguration) async throws -> ACPStatusResponse {
        let (sessionID, _) = try await findTurn(id: taskID, config: config)
        return try await sendEmpty("/api/sessions/\(sessionID)/turns/\(taskID)/cancel", method: "POST", config: config)
    }

    func fetchTaskEvents(taskID: String, config: ACPGatewayConfiguration) async throws -> [ACPBufferedEvent] {
        let (sessionID, _) = try await findTurn(id: taskID, config: config)
        let response: ACPBufferedEventsResponse = try await get(
            "/api/sessions/\(sessionID)/turns/\(taskID)/events",
            config: config
        )
        return response.events
    }

    func streamTask(id: String, config: ACPGatewayConfiguration) -> AsyncThrowingStream<ACPStreamFrame, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    let (sessionID, _) = try await findTurn(id: id, config: config)
                    let request = try makeRequest(
                        path: "/api/sessions/\(sessionID)/turns/\(id)/stream",
                        method: "GET",
                        config: config,
                        accept: "text/event-stream",
                        timeout: 60 * 60 * 24
                    )

                    let (bytes, response) = try await session.bytes(for: request)
                    try validate(response: response, data: Data())

                    var eventName: String?
                    var dataLines: [String] = []

                    for try await line in bytes.lines {
                        try Task.checkCancellation()

                        if line.isEmpty {
                            if let frame = try decodeFrame(eventName: eventName, dataLines: dataLines) {
                                continuation.yield(frame)
                            }
                            eventName = nil
                            dataLines.removeAll(keepingCapacity: true)
                            continue
                        }

                        if line.hasPrefix("event:") {
                            eventName = String(line.dropFirst("event:".count)).trimmingCharacters(in: .whitespaces)
                        } else if line.hasPrefix("data:") {
                            let data = String(line.dropFirst("data:".count)).trimmingCharacters(in: .whitespaces)
                            dataLines.append(data)
                        }
                    }

                    if let frame = try decodeFrame(eventName: eventName, dataLines: dataLines) {
                        continuation.yield(frame)
                    }

                    continuation.finish()
                } catch is CancellationError {
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }

            continuation.onTermination = { _ in
                task.cancel()
            }
        }
    }

    private func get<T: Decodable>(
        _ path: String,
        config: ACPGatewayConfiguration,
        queryItems: [URLQueryItem] = [],
        requiresAuth: Bool = true
    ) async throws -> T {
        let request = try makeRequest(
            path: path,
            method: "GET",
            config: config,
            queryItems: queryItems,
            requiresAuth: requiresAuth
        )
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try decode(T.self, from: data)
    }

    private func send<T: Decodable, Body: Encodable>(
        _ path: String,
        method: String,
        body: Body,
        config: ACPGatewayConfiguration
    ) async throws -> T {
        var request = try makeRequest(path: path, method: method, config: config)
        request.httpBody = try JSONEncoder().encode(body)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try decode(T.self, from: data)
    }

    private func sendEmpty<T: Decodable>(
        _ path: String,
        method: String,
        config: ACPGatewayConfiguration
    ) async throws -> T {
        var request = try makeRequest(path: path, method: method, config: config)
        request.httpBody = Data()
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try decode(T.self, from: data)
    }

    private func sendWithoutBody(_ path: String, method: String, config: ACPGatewayConfiguration) async throws {
        let request = try makeRequest(path: path, method: method, config: config)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
    }

    private func resolveProject(config: ACPGatewayConfiguration) async throws -> ACPProject {
        let projectPath = try await resolvedProjectPath(config: config)
        let projects = try await fetchProjects(config: config)
        if let existing = projects.first(where: { $0.path == projectPath }) {
            return existing
        }

        let name = URL(fileURLWithPath: projectPath).lastPathComponent
        return try await createProject(
            ACPProjectRequest(name: name.isEmpty ? "Home" : name, path: projectPath),
            config: config
        )
    }

    private func resolvedProjectPath(config: ACPGatewayConfiguration) async throws -> String {
        let cwd = config.trimmedCWD
        if cwd.isEmpty == false {
            return cwd
        }

        return try await fetchWorkdir(config: config)
    }

    private func resolveSession(project: ACPProject, prompt: String, config: ACPGatewayConfiguration) async throws -> ACPSession {
        let sessions = try await fetchSessions(projectID: project.id, config: config)
        if let existing = sessions
            .filter({ $0.agent == config.selectedAgent && $0.status != "cancelled" })
            .sorted(by: sortSessionByUpdate)
            .first {
            return existing
        }

        return try await createSession(
            ACPSessionRequest(
                projectId: project.id,
                agent: config.selectedAgent,
                title: String(prompt.prefix(80))
            ),
            config: config
        )
    }

    private func findTurn(id: String, config: ACPGatewayConfiguration) async throws -> (sessionID: String, turn: ACPTask) {
        if let turn = try? await fetchTurns(filter: ACPTurnFilter(limit: 200), config: config).first(where: { $0.id == id }) {
            return (turn.sessionId, turn)
        }

        let sessions = try await fetchSessions(config: config).sorted(by: sortSessionByUpdate)
        for acpSession in sessions {
            let detail = try await fetchSessionDetail(id: acpSession.id, config: config)
            if let turn = detail.turns.first(where: { $0.id == id }) {
                return (detail.id, turn)
            }
        }

        throw ACPGatewayError.message("找不到运行记录: \(id)")
    }

    private func sortedTurns(_ turns: [ACPTask]) -> [ACPTask] {
        turns.sorted { lhs, rhs in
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
    }

    private func sortSessionByUpdate(_ lhs: ACPSession, _ rhs: ACPSession) -> Bool {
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

    private func decodeFrame(eventName: String?, dataLines: [String]) throws -> ACPStreamFrame? {
        guard let eventName, dataLines.isEmpty == false else {
            return nil
        }

        let payload = dataLines.joined(separator: "\n")
        guard let data = payload.data(using: .utf8) else {
            throw ACPGatewayError.message("SSE 数据不是有效 UTF-8")
        }

        let decoder = JSONDecoder()
        switch eventName {
        case "status":
            return .status(try decoder.decode(ACPTask.self, from: data))
        case "event":
            return .event(try decoder.decode(ACPStreamEvent.self, from: data))
        case "permission":
            return .permission(try decoder.decode(ACPPermissionPrompt.self, from: data))
        default:
            return nil
        }
    }

    private func makeRequest(
        path: String,
        method: String,
        config: ACPGatewayConfiguration,
        queryItems: [URLQueryItem] = [],
        accept: String = "application/json",
        timeout: TimeInterval = 60,
        requiresAuth: Bool = true
    ) throws -> URLRequest {
        guard let baseURL = try resolvedBaseURL(from: config.trimmedBaseURL) else {
            throw ACPGatewayError.message("网关地址不合法")
        }

        let cleanPath = path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        var url = baseURL
        if cleanPath.isEmpty == false {
            for component in cleanPath.split(separator: "/") {
                url.append(path: String(component))
            }
        }

        if queryItems.isEmpty == false {
            guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
                throw ACPGatewayError.message("网关地址不合法")
            }
            components.queryItems = queryItems
            guard let resolvedURL = components.url else {
                throw ACPGatewayError.message("网关地址不合法")
            }
            url = resolvedURL
        }

        var request = URLRequest(url: url)
        request.httpMethod = method
        request.timeoutInterval = timeout
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue(accept, forHTTPHeaderField: "Accept")

        if requiresAuth, config.trimmedToken.isEmpty == false {
            request.setValue("Bearer \(config.trimmedToken)", forHTTPHeaderField: "Authorization")
        }

        return request
    }

    private func resolvedBaseURL(from rawValue: String) throws -> URL? {
        guard rawValue.isEmpty == false else {
            throw ACPGatewayError.message("请先填写 Gateway 地址")
        }

        if let url = URL(string: rawValue), url.scheme != nil {
            return url
        }

        return URL(string: "http://\(rawValue)")
    }

    private func validate(response: URLResponse, data: Data) throws {
        guard let httpResponse = response as? HTTPURLResponse else {
            throw ACPGatewayError.message("无效的 HTTP 响应")
        }

        guard (200..<300).contains(httpResponse.statusCode) else {
            let message = String(data: data, encoding: .utf8)?
                .trimmingCharacters(in: .whitespacesAndNewlines)
            throw ACPGatewayError.message(message?.isEmpty == false ? message! : "请求失败 (\(httpResponse.statusCode))")
        }
    }

    private func decode<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        do {
            return try JSONDecoder().decode(T.self, from: data)
        } catch {
            let snippet = String(data: data, encoding: .utf8) ?? "<non-utf8>"
            throw ACPGatewayError.message("响应解析失败: \(error.localizedDescription)\n\(snippet)")
        }
    }
}

enum ACPGatewayError: LocalizedError {
    case message(String)

    var errorDescription: String? {
        switch self {
        case .message(let value):
            return value
        }
    }
}
