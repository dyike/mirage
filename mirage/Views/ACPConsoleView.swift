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

    private let pageModules: [ACPModuleKind] = [.gateway, .composer, .queue, .workspace]

    var body: some View {
        VStack(spacing: 0) {
            ACPModuleRail(modules: pageModules, selectedModule: $selectedModule)
                .padding(.horizontal, 16)
                .padding(.top, 12)
                .padding(.bottom, 10)
                .onChange(of: selectedModule) { _, _ in
                    focusedField = nil
                }

            TabView(selection: $selectedModule) {
                ForEach(pageModules) { module in
                    modulePage(module)
                        .tag(module)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
        }
        .background(ACPTerminalBackdrop().ignoresSafeArea())
        .navigationTitle("Mirage")
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(ACPTheme.canvas.opacity(0.92), for: .navigationBar)
        .toolbarBackground(.visible, for: .navigationBar)
        .tint(ACPTheme.accent)
        .task {
            await viewModel.loadIfNeeded()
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
    private func modulePage(_ module: ACPModuleKind) -> some View {
        ScrollView {
            VStack(spacing: 18) {
                if module == .gateway {
                    ACPHeaderSection(viewModel: viewModel)
                } else {
                    ACPPageBanner(module: module)
                }

                moduleContent(module)
            }
            .padding(.horizontal, 16)
            .padding(.top, 4)
            .padding(.bottom, 28)
            .contentShape(Rectangle())
            .onTapGesture {
                focusedField = nil
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .refreshable {
            await viewModel.refreshHealth()
            await viewModel.refreshAgents()
        }
    }

    @ViewBuilder
    private func moduleContent(_ module: ACPModuleKind) -> some View {
        switch module {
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
        case .context, .conversation, .actionCenter, .trace:
            EmptyView()
        }
    }
}
