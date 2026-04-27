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
    @State private var selectedPage: ACPModuleKind = .gateway
    @FocusState private var focusedField: ACPConsoleFocusField?

    private let pages: [ACPModuleKind] = [.gateway, .queue, .workspace, .composer]

    var body: some View {
        VStack(spacing: 0) {
            ACPModuleRail(modules: pages, selectedModule: $selectedPage)
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
                .background(ACPTheme.canvas.opacity(0.94))
                .overlay(alignment: .bottom) {
                    Rectangle().fill(ACPTheme.line).frame(height: 1)
                }
                .onChange(of: selectedPage) { _, _ in
                    focusedField = nil
                }

            TabView(selection: $selectedPage) {
                ForEach(pages) { page in
                    pageView(page)
                        .tag(page)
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

    @ViewBuilder
    private func pageView(_ page: ACPModuleKind) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                switch page {
                case .gateway:
                    ACPHeaderSection(viewModel: viewModel)
                    ACPConnectionSection(
                        viewModel: viewModel,
                        revealToken: $revealToken,
                        focusedField: $focusedField
                    )
                case .queue:
                    ACPPageBanner(module: .queue)
                    ACPTaskListSection(
                        viewModel: viewModel,
                        focusedField: $focusedField,
                        onSelectTask: {
                            selectedPage = .workspace
                        }
                    )
                case .workspace:
                    ACPPageBanner(module: .workspace)
                    ACPTaskWorkspaceView(viewModel: viewModel)
                case .composer:
                    ACPPageBanner(module: .composer)
                    ACPComposerSection(viewModel: viewModel, focusedField: $focusedField)
                case .context, .conversation, .actionCenter, .trace:
                    EmptyView()
                }
            }
            .padding(.bottom, 34)
            .contentShape(Rectangle())
            .onTapGesture {
                focusedField = nil
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .refreshable {
            await viewModel.refreshHealth()
            await viewModel.refreshAgents()
            await viewModel.refreshTasks()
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
}
