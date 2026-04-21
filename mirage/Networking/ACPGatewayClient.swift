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

    func createTask(config: ACPGatewayConfiguration, prompt: String) async throws -> ACPTask {
        let body = ACPTaskRequest(
            agent: config.selectedAgent,
            prompt: prompt,
            cwd: config.trimmedCWD.isEmpty ? nil : config.trimmedCWD
        )
        var request = try makeRequest(path: "/api/tasks", method: "POST", config: config)
        request.httpBody = try JSONEncoder().encode(body)

        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPTask.self, from: data)
    }

    func fetchTask(id: String, config: ACPGatewayConfiguration) async throws -> ACPTask {
        let request = try makeRequest(path: "/api/tasks/\(id)", method: "GET", config: config)
        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
        return try JSONDecoder().decode(ACPTask.self, from: data)
    }

    func approve(taskID: String, toolCallID: String, optionID: String, config: ACPGatewayConfiguration) async throws {
        var request = try makeRequest(path: "/api/tasks/\(taskID)/approve", method: "POST", config: config)
        request.httpBody = try JSONEncoder().encode(ACPApproveRequest(toolCallId: toolCallID, optionId: optionID))

        let (data, response) = try await session.data(for: request)
        try validate(response: response, data: data)
    }

    func streamTask(id: String, config: ACPGatewayConfiguration) -> AsyncThrowingStream<ACPStreamFrame, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    var request = try makeRequest(
                        path: "/api/tasks/\(id)/stream",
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
        accept: String = "application/json",
        timeout: TimeInterval = 60,
        requiresAuth: Bool = true
    ) throws -> URLRequest {
        guard let url = try resolvedBaseURL(from: config.trimmedBaseURL)?.appending(path: path) else {
            throw ACPGatewayError.message("网关地址不合法")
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
