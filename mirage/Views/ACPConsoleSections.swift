import SwiftUI

struct ACPHeaderSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 14) {
                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 8) {
                        Text("MIRAGE")
                            .font(ACPFont.mono(18, weight: .bold))
                            .tracking(2.2)
                            .foregroundStyle(ACPTheme.accent)
                        Text("// local agents")
                            .font(ACPFont.mono(11, weight: .medium))
                            .foregroundStyle(ACPTheme.softText)
                    }

                    Text("家里的 Agent 控制台")
                        .font(ACPFont.mono(15, weight: .semibold))
                        .foregroundStyle(ACPTheme.text)
                        .lineLimit(2)

                    Text("把家里的各种 agent 收进一个顺手的移动 TUI：管理 Session、发送 Turn、查看进度、处理审批。")
                        .font(ACPFont.mono(11))
                        .foregroundStyle(ACPTheme.mutedText)
                        .fixedSize(horizontal: false, vertical: true)
                }

                Spacer(minLength: 10)
                ACPHealthBadge(state: viewModel.healthState)
            }
            .padding(.horizontal, 20)
            .padding(.top, 20)
            .padding(.bottom, 14)

            ACPHeroCommandLine(viewModel: viewModel)
                .padding(.horizontal, 20)
                .padding(.bottom, 12)

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ACPMetricPill(label: "agents", value: "\(viewModel.availableAgents.count)", tint: ACPTheme.good)
                    ACPMetricPill(label: "sessions", value: "\(viewModel.sessions.count)", tint: ACPTheme.accent)
                    ACPMetricPill(label: "active", value: "\(activeSessionCount)", tint: ACPTheme.cyan)
                    ACPMetricPill(label: "approval", value: "\(approvalCount)", tint: ACPTheme.warn)
                }
                .padding(.horizontal, 20)
                .padding(.bottom, 16)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(ACPTheme.panel.opacity(0.38))
        .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
    }

    private var activeSessionCount: Int {
        viewModel.sessions.filter { $0.status == "running" }.count
    }

    private var approvalCount: Int {
        viewModel.tasks.reduce(into: 0) { result, task in
            result += viewModel.detail(for: task).pendingPermissionCount
        }
    }
}

private struct ACPHeroCommandLine: View {
    @ObservedObject var viewModel: ACPConsoleViewModel

    var body: some View {
        HStack(spacing: 9) {
            Text(">")
                .font(ACPFont.mono(13, weight: .bold))
                .foregroundStyle(ACPTheme.accent)
            Text(commandText)
                .font(ACPFont.mono(12, weight: .medium))
                .foregroundStyle(ACPTheme.text)
                .lineLimit(1)
            Spacer(minLength: 8)
            Circle()
                .fill(ACPTheme.accentSoft)
                .frame(width: 8, height: 8)
                .shadow(color: ACPTheme.accentSoft.opacity(0.8), radius: 6)
        }
        .padding(.horizontal, 13)
        .padding(.vertical, 10)
        .background(ACPTheme.ink.opacity(0.50))
        .overlay(alignment: .top) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
        .overlay(alignment: .bottom) { Rectangle().fill(ACPTheme.line).frame(height: 1) }
    }

    private var commandText: String {
        let agent = viewModel.configuration.selectedAgent.isEmpty ? "agent" : viewModel.configuration.selectedAgent
        let cwd = viewModel.configuration.trimmedCWD.isEmpty ? "~" : viewModel.configuration.trimmedCWD
        return "\(agent) @ \(cwd)"
    }
}

struct ACPConnectionSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    @Binding var revealToken: Bool
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding

    var body: some View {
        ACPModulePanel(module: .gateway) {
            VStack(spacing: 12) {
                ACPField(title: "控制台地址") {
                    TextField("http://127.0.0.1:7080", text: binding(\.baseURL))
                        .textInputAutocapitalization(.never)
                        .keyboardType(.URL)
                        .autocorrectionDisabled()
                        .focused(focusedField, equals: .baseURL)
                }

                ACPField(title: "访问令牌") {
                    HStack(spacing: 8) {
                        Group {
                            if revealToken {
                                TextField("没有开启鉴权可留空", text: binding(\.token))
                                    .focused(focusedField, equals: .token)
                            } else {
                                SecureField("没有开启鉴权可留空", text: binding(\.token))
                                    .focused(focusedField, equals: .token)
                            }
                        }
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()

                        Button {
                            revealToken.toggle()
                        } label: {
                            Image(systemName: revealToken ? "eye.slash" : "eye")
                                .foregroundStyle(ACPTheme.text)
                        }
                        .buttonStyle(.plain)
                    }
                }

                HStack(spacing: 10) {
                    ACPTUIButton(
                        title: "同步 Agent",
                        isLoading: viewModel.isLoadingAgents
                    ) {
                        focusedField.wrappedValue = nil
                        Task {
                            await viewModel.refreshHealth()
                            await viewModel.refreshAgents()
                        }
                    }

                    Text("\(viewModel.availableAgents.count) agent\(viewModel.availableAgents.count == 1 ? "" : "s")")
                        .font(ACPFont.mono(11))
                        .foregroundStyle(ACPTheme.softText)

                    Spacer()
                }
            }
        }
    }

    private func binding(_ keyPath: WritableKeyPath<ACPGatewayConfiguration, String>) -> Binding<String> {
        Binding(
            get: { viewModel.configuration[keyPath: keyPath] },
            set: { viewModel.configuration[keyPath: keyPath] = $0 }
        )
    }
}

struct ACPComposerSection: View {
    @ObservedObject var viewModel: ACPConsoleViewModel
    var focusedField: FocusState<ACPConsoleFocusField?>.Binding

    var body: some View {
        ACPModulePanel(module: .composer) {
            VStack(spacing: 12) {
                ACPField(title: "Agent") {
                    if viewModel.availableAgents.isEmpty {
                        HStack(spacing: 8) {
                            Image(systemName: "antenna.radiowaves.left.and.right.slash")
                            Text("先同步 Agent 列表")
                        }
                        .font(.footnote)
                        .foregroundStyle(ACPTheme.mutedText)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 8) {
                                ForEach(viewModel.availableAgents, id: \.self) { agent in
                                    Button {
                                        viewModel.selectAgent(agent)
                                    } label: {
                                        Text(agent)
                                            .font(.footnote.monospaced().weight(.semibold))
                                            .padding(.horizontal, 10)
                                            .padding(.vertical, 8)
                                            .foregroundStyle(viewModel.isSelectedAgent(agent) ? Color.black : ACPTheme.text)
                                            .background(
                                                viewModel.isSelectedAgent(agent)
                                                ? ACPTheme.accentSoft
                                                : ACPTheme.panelElevated
                                            )
                                            .clipShape(Capsule())
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                        }
                    }
                }

                ACPField(title: "工作目录") {
                    TextField("/tmp", text: binding(\.cwd))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused(focusedField, equals: .cwd)
                }

                ACPField(title: "消息内容") {
                    TextEditor(text: $viewModel.prompt)
                        .frame(minHeight: 128)
                        .scrollContentBackground(.hidden)
                        .foregroundStyle(ACPTheme.text)
                        .focused(focusedField, equals: .prompt)
                }

                HStack {
                    ACPTUIButton(
                        title: "开始执行",
                        isLoading: viewModel.isSubmitting,
                        isDisabled: viewModel.isSubmitting,
                        tone: .success
                    ) {
                        focusedField.wrappedValue = nil
                        Task { await viewModel.submitPrompt() }
                    }

                    Spacer()

                    Text(viewModel.configuration.trimmedCWD.isEmpty ? "未设置工作目录" : viewModel.configuration.trimmedCWD)
                        .font(.caption.monospaced())
                        .foregroundStyle(ACPTheme.softText)
                        .lineLimit(1)
                }
            }
        }
    }

    private func binding(_ keyPath: WritableKeyPath<ACPGatewayConfiguration, String>) -> Binding<String> {
        Binding(
            get: { viewModel.configuration[keyPath: keyPath] },
            set: { viewModel.configuration[keyPath: keyPath] = $0 }
        )
    }
}
