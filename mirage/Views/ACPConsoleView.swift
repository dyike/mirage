import SwiftUI

enum ACPConsoleFocusField: Hashable {
    case baseURL
    case token
    case cwd
    case prompt
    case queueSearch
}

struct ACPConsoleView: View {
    @StateObject private var viewModel = ACPConsoleViewModel()
    @State private var revealToken = false
    @State private var selectedModule: ACPModuleKind = .gateway
    @FocusState private var focusedField: ACPConsoleFocusField?

    private let pageModules: [ACPModuleKind] = [.gateway, .composer, .queue, .workspace, .reference]

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                ACPHeaderSection(viewModel: viewModel)
                ACPModuleRail(modules: pageModules, selectedModule: $selectedModule)
                    .onChange(of: selectedModule) { _, _ in
                        focusedField = nil
                    }
                activeModuleView
            }
            .padding(16)
            .contentShape(Rectangle())
            .onTapGesture {
                focusedField = nil
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .background(ACPTheme.canvas.ignoresSafeArea())
        .navigationTitle("ACP Gateway")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(ACPTheme.canvas, for: .navigationBar)
        .toolbarBackground(.visible, for: .navigationBar)
        .toolbarColorScheme(.dark, for: .navigationBar)
        .preferredColorScheme(.dark)
        .task {
            await viewModel.loadIfNeeded()
        }
        .refreshable {
            await viewModel.refreshHealth()
            await viewModel.refreshAgents()
        }
        .alert("请求失败", isPresented: errorBinding) {
            Button("知道了") {
                viewModel.clearError()
            }
        } message: {
            Text(viewModel.lastErrorMessage ?? "")
        }
    }

    private var errorBinding: Binding<Bool> {
        Binding(
            get: { viewModel.lastErrorMessage != nil },
            set: { newValue in
                if newValue == false {
                    viewModel.clearError()
                }
            }
        )
    }

    @ViewBuilder
    private var activeModuleView: some View {
        switch selectedModule {
        case .gateway:
            ACPConnectionSection(
                viewModel: viewModel,
                revealToken: $revealToken,
                focusedField: $focusedField
            )
        case .composer:
            ACPComposerSection(viewModel: viewModel, focusedField: $focusedField)
        case .queue:
            ACPTaskListSection(viewModel: viewModel, focusedField: $focusedField)
        case .workspace:
            ACPTaskWorkspaceView(viewModel: viewModel)
        case .reference:
            ACPReferenceSection()
        case .context, .conversation, .actionCenter, .trace:
            EmptyView()
        }
    }
}
