import Foundation

struct ACPGatewayConfiguration: Codable, Equatable {
    var baseURL: String = "http://127.0.0.1:7080"
    var token: String = ""
    var cwd: String = "/Users/me/project"
    var selectedAgent: String = ""

    var trimmedBaseURL: String {
        baseURL.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var trimmedToken: String {
        token.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var trimmedCWD: String {
        cwd.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

struct ACPHealthResponse: Decodable, Equatable {
    let status: String
}

struct ACPGatewayInfo: Codable, Equatable {
    let version: String
    let startTime: String
    let uptimeSec: Double
    let connections: Int
    let agents: Int
}

struct ACPSystemInfo: Codable, Equatable {
    let goroutines: Int
    let heapMB: Double
    let allocMB: Double
    let diskTotalGB: Double
    let diskFreeGB: Double
    let diskUsedPct: Double
}

struct ACPWorkdirResponse: Decodable, Equatable {
    let workdir: String
}

struct ACPTokenkitOverview: Decodable, Equatable {
    let sync: ACPTokenkitSyncStatus?
    let totals: [String: ACPTokenUsageSummary]
    let projects: [ACPTokenScopedUsage]
    let sessions: [ACPTokenScopedUsage]
    let timeline: [ACPTokenTimeBucket]
    let records: [ACPTokenUsageRecord]
    let codexStatus: ACPCodexStatusSnapshot?
}

struct ACPTokenkitSyncStatus: Decodable, Equatable {
    let enabled: Bool
    let running: Bool
    let intervalSeconds: Double?
    let lastStartedAt: String?
    let lastFinishedAt: String?
    let lastError: String?
    let lastErrors: [String: String]?
}

struct ACPTokenkitScanResponse: Decodable, Equatable {
    let target: String
    let stats: [String: ACPTokenkitScanStats]
}

struct ACPTokenkitScanStats: Decodable, Equatable {
    let filesScanned: Int
    let recordsSeen: Int
}

struct ACPTokenUsageSummary: Decodable, Equatable {
    let localDate: String?
    let app: String?
    let source: String?
    let model: String?
    let measurementMethod: String?
    let inputTokens: Int
    let outputTokens: Int
    let cachedInputTokens: Int
    let reasoningTokens: Int
    let toolTokens: Int
    let unsplitTokens: Int
    let totalTokens: Int
    let records: Int
    let estimatedCostUsd: Double?
}

struct ACPTokenScopedUsage: Identifiable, Decodable, Equatable {
    let id: String
    let name: String?
    let path: String?
    let projectId: String?
    let agent: String?
    let match: String
    let totals: ACPTokenUsageSummary
}

struct ACPTokenTimeBucket: Identifiable, Decodable, Equatable {
    let localDate: String
    let app: String?
    let inputTokens: Int
    let outputTokens: Int
    let cachedInputTokens: Int
    let reasoningTokens: Int
    let toolTokens: Int
    let unsplitTokens: Int
    let totalTokens: Int
    let records: Int
    let estimatedCostUsd: Double?

    var id: String { "\(localDate)-\(app ?? "unknown")" }
}

struct ACPTokenUsageRecord: Identifiable, Decodable, Equatable {
    let id: Int?
    let source: String
    let app: String
    let externalId: String
    let startedAt: String
    let localDate: String
    let measurementMethod: String
    let model: String?
    let inputTokens: Int
    let outputTokens: Int
    let cachedInputTokens: Int
    let reasoningTokens: Int
    let toolTokens: Int
    let unsplitTokens: Int
    let totalTokens: Int
    let category: String?
    let workspace: String?

    var stableID: String { "\(source)-\(externalId)" }
}

struct ACPCodexStatusSnapshot: Decodable, Equatable {
    let capturedAt: String
    let model: String?
    let accountEmail: String?
    let accountPlan: String?
    let sessionId: String?
}

struct ACPAgentsResponse: Decodable, Equatable {
    let agents: [ACPAgentDetail]
}

struct ACPAgentDetail: Identifiable, Codable, Equatable {
    let id: String
    let name: String
    let command: String
    let args: [String]
    let status: String
    let activeTurns: Int
    let totalSessions: Int
    let totalTurns: Int
}

struct ACPAgentRequest: Encodable, Equatable {
    let id: String
    let name: String
    let command: String
    let args: [String]
}

struct ACPFilesResponse: Decodable, Equatable {
    let path: String
    let parent: String?
    let files: [ACPFileEntry]
}

struct ACPFileEntry: Identifiable, Codable, Equatable {
    let name: String
    let path: String
    let isDir: Bool
    let modTime: String

    var id: String { path }
}

struct ACPProject: Identifiable, Codable, Equatable {
    let id: String
    let name: String
    let path: String
    let createdAt: String
}

struct ACPProjectRequest: Encodable, Equatable {
    let name: String
    let path: String
}

struct ACPProjectsResponse: Decodable, Equatable {
    let projects: [ACPProject]
}

struct ACPProfile: Identifiable, Codable, Equatable {
    let id: String
    let name: String
    let description: String?
    let agentId: String
    let systemPrompt: String
    let icon: String?
    let createdAt: String
    let updatedAt: String
}

struct ACPProfileRequest: Encodable, Equatable {
    let name: String
    let agentId: String
    let systemPrompt: String
    let description: String
    let icon: String
}

struct ACPProfilesResponse: Decodable, Equatable {
    let profiles: [ACPProfile]
}

struct ACPSession: Identifiable, Codable, Equatable {
    let id: String
    let projectId: String
    let agent: String
    let profileId: String?
    let title: String?
    let status: String
    let cwd: String
    let createdAt: String
    let updatedAt: String

    var updatedDate: Date? {
        ACPDateParser.parse(updatedAt)
    }
}

struct ACPSessionDetail: Identifiable, Codable, Equatable {
    let id: String
    let projectId: String
    let agent: String
    let profileId: String?
    let title: String?
    let status: String
    let cwd: String
    let createdAt: String
    let updatedAt: String
    let turns: [ACPTask]
}

struct ACPSessionRequest: Encodable, Equatable {
    let projectId: String
    let agent: String
    let profileId: String?
    let title: String?
}

struct ACPSessionsResponse: Decodable, Equatable {
    let sessions: [ACPSession]
}

struct ACPTurnRequest: Encodable, Equatable {
    let prompt: String
}

struct ACPTask: Identifiable, Codable, Equatable {
    let id: String
    let sessionId: String
    let agent: String
    let prompt: String
    let cwd: String
    let status: String
    let result: String?
    let error: String?
    let createdAt: String
    let updatedAt: String

    var createdDate: Date? {
        ACPDateParser.parse(createdAt)
    }

    var updatedDate: Date? {
        ACPDateParser.parse(updatedAt)
    }

    var terminalSummary: String? {
        if let result, result.isEmpty == false {
            return result
        }

        if let error, error.isEmpty == false {
            return error
        }

        return nil
    }
}

struct ACPPermissionPrompt: Codable, Equatable, Identifiable {
    let toolCallId: String
    let title: String
    let kind: String
    let options: [ACPPermissionOption]

    var id: String { toolCallId }
}

struct ACPPermissionOption: Codable, Equatable, Identifiable {
    let optionId: String
    let name: String
    let kind: String

    var id: String { optionId }
}

struct ACPApproveRequest: Encodable, Equatable {
    let toolCallId: String
    let optionId: String
}

struct ACPStatusResponse: Decodable, Equatable {
    let status: String
}

struct ACPTurnsResponse: Decodable, Equatable {
    let turns: [ACPTask]
}

struct ACPTurnFilter: Equatable {
    var status: String?
    var agent: String?
    var sessionID: String?
    var limit: Int?

    var queryItems: [URLQueryItem] {
        var items: [URLQueryItem] = []
        if let status, status.isEmpty == false {
            items.append(URLQueryItem(name: "status", value: status))
        }
        if let agent, agent.isEmpty == false {
            items.append(URLQueryItem(name: "agent", value: agent))
        }
        if let sessionID, sessionID.isEmpty == false {
            items.append(URLQueryItem(name: "sessionId", value: sessionID))
        }
        if let limit {
            items.append(URLQueryItem(name: "limit", value: "\(limit)"))
        }
        return items
    }
}

struct ACPBufferedEventsResponse: Decodable, Equatable {
    let events: [ACPBufferedEvent]
}

struct ACPBufferedEvent: Identifiable, Codable, Equatable {
    let time: String
    let type: String
    let data: ACPJSONValue

    var id: String { "\(time)-\(type)" }

    var date: Date? {
        ACPDateParser.parse(time)
    }
}

struct ACPStreamEvent: Codable, Equatable {
    let type: String
    let delta: String?
    let content: String?
    let reason: String?
    let error: String?
    let toolCall: ACPToolCall?
}

struct ACPToolCall: Codable, Equatable {
    let type: String?
    let id: String?
    let name: String?
    let arguments: [String: ACPJSONValue]?
    let thoughtSignature: String?
}

enum ACPJSONValue: Codable, Equatable {
    case string(String)
    case number(Double)
    case bool(Bool)
    case object([String: ACPJSONValue])
    case array([ACPJSONValue])
    case null

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let value = try? container.decode(Bool.self) {
            self = .bool(value)
        } else if let value = try? container.decode(Double.self) {
            self = .number(value)
        } else if let value = try? container.decode(String.self) {
            self = .string(value)
        } else if let value = try? container.decode([String: ACPJSONValue].self) {
            self = .object(value)
        } else if let value = try? container.decode([ACPJSONValue].self) {
            self = .array(value)
        } else {
            throw DecodingError.typeMismatch(
                ACPJSONValue.self,
                DecodingError.Context(codingPath: decoder.codingPath, debugDescription: "Unsupported JSON value")
            )
        }
    }

    func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .string(let value):
            try container.encode(value)
        case .number(let value):
            try container.encode(value)
        case .bool(let value):
            try container.encode(value)
        case .object(let value):
            try container.encode(value)
        case .array(let value):
            try container.encode(value)
        case .null:
            try container.encodeNil()
        }
    }

    var prettyPrinted: String {
        switch self {
        case .string(let value):
            return value
        case .number(let value):
            return value.formatted()
        case .bool(let value):
            return value ? "true" : "false"
        case .object(let value):
            guard let data = try? JSONEncoder.pretty.encode(value),
                  let text = String(data: data, encoding: .utf8) else {
                return "{…}"
            }
            return text
        case .array(let value):
            guard let data = try? JSONEncoder.pretty.encode(value),
                  let text = String(data: data, encoding: .utf8) else {
                return "[…]"
            }
            return text
        case .null:
            return "null"
        }
    }
}

enum ACPStreamFrame: Equatable {
    case status(ACPTask)
    case event(ACPStreamEvent)
    case permission(ACPPermissionPrompt)
}

enum ACPDateParser {
    private static let formatters: [ISO8601DateFormatter] = {
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        fractional.timeZone = TimeZone(secondsFromGMT: 0)

        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        plain.timeZone = TimeZone(secondsFromGMT: 0)

        return [fractional, plain]
    }()

    static func parse(_ value: String) -> Date? {
        for formatter in formatters {
            if let date = formatter.date(from: value) {
                return date
            }
        }
        return nil
    }
}

extension JSONEncoder {
    static var pretty: JSONEncoder {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        return encoder
    }
}
