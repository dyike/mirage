import Foundation

protocol ACPGatewayServicing {
    func fetchHealth(config: ACPGatewayConfiguration) async throws -> ACPHealthResponse
    func fetchAgents(config: ACPGatewayConfiguration) async throws -> [String]
    func fetchTasks(config: ACPGatewayConfiguration) async throws -> [ACPTask]
    func createTask(config: ACPGatewayConfiguration, prompt: String) async throws -> ACPTask
    func fetchTask(id: String, config: ACPGatewayConfiguration) async throws -> ACPTask
    func approve(taskID: String, toolCallID: String, optionID: String, config: ACPGatewayConfiguration) async throws
    func streamTask(id: String, config: ACPGatewayConfiguration) -> AsyncThrowingStream<ACPStreamFrame, Error>
}
