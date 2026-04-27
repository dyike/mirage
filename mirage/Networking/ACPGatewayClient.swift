import Foundation

struct ACPGatewayClient: ACPGatewayServicing {
    private let session: URLSession

    init(session: URLSession = .shared) {
        self.session = session
    }

    func fetchHealth(config: ACPGatewayConfiguration) async throws -> ACPHealthResponse {
        let request = try makeRequest(path: "/healthz", method: "GET", config: config, requiresAuth: false)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPHealthResponse.self, from: data)
    }

    func fetchAgents(config: ACPGatewayConfiguration) async throws -> [String] {
        let request = try makeRequest(path: "/api/agents", method: "GET", config: config)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPAgentsResponse.self, from: data).agents
    }

    func fetchTasks(config: ACPGatewayConfiguration) async throws -> [ACPTask] {
        let sessions = try await fetchSessions(config: config).sorted(by: sortSessionByUpdate)
        var turns: [ACPTask] = []
        for acpSession in sessions {
            let detail = try await fetchSessionDetail(id: acpSession.id, config: config)
            turns.append(contentsOf: detail.turns)
        }

        return turns.sorted { lhs, rhs in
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

    func createTask(config: ACPGatewayConfiguration, prompt: String) async throws -> ACPTask {
        let project = try await resolveProject(config: config)
        let acpSession = try await resolveSession(project: project, prompt: prompt, config: config)
        var request = try makeRequest(path: "/api/sessions/\(acpSession.id)/turns", method: "POST", config: config)
        request.httpBody = try JSONEncoder().encode(ACPTurnRequest(prompt: prompt))

        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPTask.self, from: data)
    }

    func fetchTask(id: String, config: ACPGatewayConfiguration) async throws -> ACPTask {
        let (_, turn) = try await findTurn(id: id, config: config)
        return turn
    }

    func approve(taskID: String, toolCallID: String, optionID: String, config: ACPGatewayConfiguration) async throws {
        let (sessionID, _) = try await findTurn(id: taskID, config: config)
        var request = try makeRequest(
            path: "/api/sessions/\(sessionID)/turns/\(taskID)/approve",
            method: "POST",
            config: config
        )
        request.httpBody = try JSONEncoder().encode(ACPApproveRequest(toolCallId: toolCallID, optionId: optionID))

        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
    }

    func streamTask(id: String, config: ACPGatewayConfiguration) -> AsyncThrowingStream<ACPStreamFrame, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    let (sessionID, _) = try await findTurn(id: id, config: config)
                    var request = try makeRequest(
                        path: "/api/sessions/\(sessionID)/turns/\(id)/stream",
                        method: "GET",
                        config: config,
                        accept: "text/event-stream",
                        timeout: 60 * 60 * 24
                    )
                    request.setValue("text/event-stream", forHTTPHeaderField: "Accept")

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

    private func resolveProject(config: ACPGatewayConfiguration) async throws -> ACPProject {
        let projectPath = try await resolvedProjectPath(config: config)
        let projects = try await fetchProjects(config: config)
        if let existing = projects.first(where: { $0.path == projectPath }) {
            return existing
        }

        let name = URL(fileURLWithPath: projectPath).lastPathComponent
        var request = try makeRequest(path: "/api/projects", method: "POST", config: config)
        request.httpBody = try JSONEncoder().encode(
            ACPProjectRequest(name: name.isEmpty ? "Home" : name, path: projectPath)
        )

        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPProject.self, from: data)
    }

    private func resolvedProjectPath(config: ACPGatewayConfiguration) async throws -> String {
        let cwd = config.trimmedCWD
        if cwd.isEmpty == false {
            return cwd
        }

        let request = try makeRequest(path: "/api/workdir", method: "GET", config: config)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPWorkdirResponse.self, from: data).workdir
    }

    private func fetchProjects(config: ACPGatewayConfiguration) async throws -> [ACPProject] {
        let request = try makeRequest(path: "/api/projects", method: "GET", config: config)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPProjectsResponse.self, from: data).projects
    }

    private func resolveSession(project: ACPProject, prompt: String, config: ACPGatewayConfiguration) async throws -> ACPSession {
        let sessions = try await fetchSessions(projectID: project.id, config: config)
        if let existing = sessions
            .filter({ $0.agent == config.selectedAgent && $0.status != "cancelled" })
            .sorted(by: sortSessionByUpdate)
            .first {
            return existing
        }

        var request = try makeRequest(path: "/api/sessions", method: "POST", config: config)
        request.httpBody = try JSONEncoder().encode(
            ACPSessionRequest(
                projectId: project.id,
                agent: config.selectedAgent,
                title: String(prompt.prefix(80))
            )
        )

        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPSession.self, from: data)
    }

    private func fetchSessions(projectID: String? = nil, config: ACPGatewayConfiguration) async throws -> [ACPSession] {
        let queryItems = projectID.map { [URLQueryItem(name: "projectId", value: $0)] } ?? []
        let request = try makeRequest(path: "/api/sessions", method: "GET", config: config, queryItems: queryItems)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPSessionsResponse.self, from: data).sessions
    }

    private func fetchSessionDetail(id: String, config: ACPGatewayConfiguration) async throws -> ACPSessionDetail {
        let request = try makeRequest(path: "/api/sessions/\(id)", method: "GET", config: config)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPSessionDetail.self, from: data)
    }

    private func findTurn(id: String, config: ACPGatewayConfiguration) async throws -> (sessionID: String, turn: ACPTask) {
        let sessions = try await fetchSessions(config: config).sorted(by: sortSessionByUpdate)
        for acpSession in sessions {
            let detail = try await fetchSessionDetail(id: acpSession.id, config: config)
            if let turn = detail.turns.first(where: { $0.id == id }) {
                return (detail.id, turn)
            }
        }

        throw ACPGatewayError.message("找不到运行记录: \(id)")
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
