import Foundation

protocol ACPGatewayServicing {
    func fetchHealth(config: ACPGatewayConfiguration) async throws -> ACPHealthResponse
    func fetchGatewayInfo(config: ACPGatewayConfiguration) async throws -> ACPGatewayInfo
    func fetchSystemInfo(config: ACPGatewayConfiguration) async throws -> ACPSystemInfo
    func fetchTokenkitOverview(config: ACPGatewayConfiguration, days: Int) async throws -> ACPTokenkitOverview
    func scanTokenkit(config: ACPGatewayConfiguration) async throws -> ACPTokenkitScanResponse
    func fetchAgentDetails(config: ACPGatewayConfiguration) async throws -> [ACPAgentDetail]
    func fetchAgents(config: ACPGatewayConfiguration) async throws -> [String]
    func fetchAgent(id: String, config: ACPGatewayConfiguration) async throws -> ACPAgentDetail
    func addAgent(_ agent: ACPAgentRequest, config: ACPGatewayConfiguration) async throws -> ACPAgentDetail
    func updateAgent(id: String, request: ACPAgentRequest, config: ACPGatewayConfiguration) async throws -> ACPAgentDetail
    func deleteAgent(id: String, config: ACPGatewayConfiguration) async throws
    func restartAgent(id: String, config: ACPGatewayConfiguration) async throws -> ACPStatusResponse
    func fetchWorkdir(config: ACPGatewayConfiguration) async throws -> String
    func fetchFiles(path: String, config: ACPGatewayConfiguration) async throws -> ACPFilesResponse
    func browse(path: String?, dirsOnly: Bool, config: ACPGatewayConfiguration) async throws -> ACPFilesResponse
    func fetchProjects(config: ACPGatewayConfiguration) async throws -> [ACPProject]
    func createProject(_ request: ACPProjectRequest, config: ACPGatewayConfiguration) async throws -> ACPProject
    func fetchProject(id: String, config: ACPGatewayConfiguration) async throws -> ACPProject
    func deleteProject(id: String, config: ACPGatewayConfiguration) async throws
    func fetchProjectFiles(projectID: String, path: String, config: ACPGatewayConfiguration) async throws -> ACPFilesResponse
    func fetchProfiles(config: ACPGatewayConfiguration) async throws -> [ACPProfile]
    func createProfile(_ request: ACPProfileRequest, config: ACPGatewayConfiguration) async throws -> ACPProfile
    func updateProfile(id: String, request: ACPProfileRequest, config: ACPGatewayConfiguration) async throws -> ACPProfile
    func deleteProfile(id: String, config: ACPGatewayConfiguration) async throws
    func fetchSessions(projectID: String?, config: ACPGatewayConfiguration) async throws -> [ACPSession]
    func createSession(_ request: ACPSessionRequest, config: ACPGatewayConfiguration) async throws -> ACPSession
    func fetchSessionDetail(id: String, config: ACPGatewayConfiguration) async throws -> ACPSessionDetail
    func deleteSession(id: String, config: ACPGatewayConfiguration) async throws
    func cancelSession(id: String, config: ACPGatewayConfiguration) async throws -> ACPStatusResponse
    func createTurn(sessionID: String, prompt: String, config: ACPGatewayConfiguration) async throws -> ACPTask
    func fetchTurns(filter: ACPTurnFilter, config: ACPGatewayConfiguration) async throws -> [ACPTask]
    func fetchTask(id: String, config: ACPGatewayConfiguration) async throws -> ACPTask
    func approve(taskID: String, toolCallID: String, optionID: String, config: ACPGatewayConfiguration) async throws
    func fetchTaskEvents(taskID: String, config: ACPGatewayConfiguration) async throws -> [ACPBufferedEvent]
    func streamTask(id: String, config: ACPGatewayConfiguration) -> AsyncThrowingStream<ACPStreamFrame, Error>
}
