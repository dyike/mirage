import Foundation

enum ACPHealthState: Equatable {
    case idle
    case online
    case error(String)
}

struct ACPPermissionState: Identifiable, Equatable {
    let prompt: ACPPermissionPrompt
    var submittedOptionID: String?
    var isSubmitting = false
    var errorMessage: String?

    var id: String { prompt.id }
}

enum ACPEventTone: Equatable {
    case status
    case thinking
    case tool
    case success
    case error
}

struct ACPEventLogItem: Identifiable, Equatable {
    let id = UUID()
    let timestamp: Date
    let channel: String
    let title: String
    let body: String
    let tone: ACPEventTone
}

struct ACPTaskDetailState: Equatable {
    var task: ACPTask
    var outputText = ""
    var thinkingText = ""
    var lastReason: String?
    var permissionPrompts: [ACPPermissionState] = []
    var eventLog: [ACPEventLogItem] = []
    var streamError: String?
    var isStreaming = false
    var textChunkCount = 0
    var thinkingChunkCount = 0
    var permissionRequestCount = 0
    var statusFrameCount = 0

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

    var pendingPermissionCount: Int {
        permissionPrompts.filter { $0.submittedOptionID == nil }.count
    }

    var eventCount: Int {
        eventLog.count
    }

    var lastActivityLine: String {
        if let latest = eventLog.last {
            return latest.title
        }

        return task.status
    }

    var statusSummary: String {
        if pendingPermissionCount > 0 {
            return "Waiting for approval"
        }

        switch task.status {
        case "pending":
            return "Queued on gateway"
        case "running":
            return thinkingText.isEmpty ? "Working through the request" : "Reasoning in progress"
        case "completed":
            return "Finished"
        case "failed":
            return "Stopped with an error"
        default:
            return task.status
        }
    }
}

enum ACPTaskQueueFilter: String, CaseIterable, Identifiable {
    case all
    case running
    case approval
    case completed
    case failed

    var id: String { rawValue }

    var title: String {
        switch self {
        case .all:
            return "All"
        case .running:
            return "Running"
        case .approval:
            return "Approval"
        case .completed:
            return "Completed"
        case .failed:
            return "Failed"
        }
    }

    func includes(task: ACPTask, detail: ACPTaskDetailState) -> Bool {
        switch self {
        case .all:
            return true
        case .running:
            return task.status == "pending" || task.status == "running"
        case .approval:
            return detail.pendingPermissionCount > 0
        case .completed:
            return task.status == "completed"
        case .failed:
            return task.status == "failed" || task.status == "cancelled"
        }
    }
}

enum ACPTaskQueueSort: String, CaseIterable, Identifiable {
    case newest
    case oldest
    case status
    case agent

    var id: String { rawValue }

    var title: String {
        switch self {
        case .newest:
            return "Newest"
        case .oldest:
            return "Oldest"
        case .status:
            return "Status"
        case .agent:
            return "Agent"
        }
    }
}

enum ACPWorkspaceTab: String, CaseIterable, Identifiable {
    case overview
    case answer
    case reasoning
    case actions
    case trace

    var id: String { rawValue }

    var title: String {
        switch self {
        case .overview:
            return "Overview"
        case .answer:
            return "Answer"
        case .reasoning:
            return "Reasoning"
        case .actions:
            return "Actions"
        case .trace:
            return "Trace"
        }
    }

    var icon: String {
        switch self {
        case .overview:
            return "square.grid.2x2"
        case .answer:
            return "text.bubble"
        case .reasoning:
            return "brain.head.profile"
        case .actions:
            return "hand.tap"
        case .trace:
            return "waveform.path.ecg"
        }
    }
}
