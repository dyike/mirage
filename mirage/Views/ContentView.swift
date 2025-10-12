import SwiftUI
import Combine

struct ContentView: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    var body: some View {
        Group {
            if horizontalSizeClass == .compact {
                CompactSessionContainer()
            } else {
                NavigationSplitView {
                    ConnectionListView()
                } detail: {
                    if let session = coordinator.activeSession {
                        VNCSessionView(viewModel: session)
                    } else {
                        PlaceholderSelectionView()
                    }
                }
                .navigationSplitViewStyle(.balanced)
            }
        }
    }
}

private struct PlaceholderSelectionView: View {
    var body: some View {
        Text("选择或创建连接")
            .font(.title2)
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
            .padding()
    }
}

private struct CompactSessionContainer: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @State private var showingConnections = false

    var body: some View {
        NavigationStack {
            Group {
                if let session = coordinator.activeSession {
                    VNCSessionView(viewModel: session)
                        .toolbarBackground(.ultraThinMaterial, for: .navigationBar)
                } else {
                    PlaceholderSelectionView()
                }
            }
            .navigationTitle(coordinator.activeSession?.profile.name ?? "Mirage VNC")
            .toolbar {
                ToolbarItem(placement: .navigationBarTrailing) {
                    Button("连接") { showingConnections = true }
                }
                if coordinator.activeSession != nil {
                    ToolbarItem(placement: .navigationBarLeading) {
                        Button("断开") { coordinator.closeSession() }
                    }
                }
            }
        }
        .sheet(isPresented: $showingConnections) {
            NavigationStack {
                ConnectionListView()
                    .navigationTitle("连接")
                    .toolbar {
                        ToolbarItem(placement: .cancellationAction) {
                            Button("完成") { showingConnections = false }
                        }
                    }
            }
            .presentationDetents([.medium, .large])
        }
        .onChange(of: coordinator.activeSession?.id) { _ in
            showingConnections = false
        }
    }
}

#if DEBUG
struct ContentView_Previews: PreviewProvider {
    static var previews: some View {
        ContentView()
            .environmentObject(AppCoordinator())
    }
}
#endif
