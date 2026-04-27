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

struct ACPAgentsResponse: Decodable, Equatable {
    let agents: [String]
}

struct ACPHealthResponse: Decodable, Equatable {
    let status: String
}

struct ACPWorkdirResponse: Decodable, Equatable {
    let workdir: String
}

struct ACPProjectsResponse: Decodable, Equatable {
    let projects: [ACPProject]
}

struct ACPSessionsResponse: Decodable, Equatable {
    let sessions: [ACPSession]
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

struct ACPSession: Identifiable, Codable, Equatable {
    let id: String
    let projectId: String
    let agent: String
    let title: String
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
    let title: String
    let status: String
    let cwd: String
    let createdAt: String
    let updatedAt: String
    let turns: [ACPTask]
}

struct ACPSessionRequest: Encodable, Equatable {
    let projectId: String
    let agent: String
    let title: String?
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
