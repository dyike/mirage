import SwiftUI

struct ContentView: View {
    @EnvironmentObject private var coordinator: AppCoordinator

    var body: some View {
        NavigationSplitView {
            ConnectionListView()
        } detail: {
            if let session = coordinator.activeSession {
                VNCSessionView(viewModel: session)
            } else {
                Text("选择或创建连接")
                    .font(.title2)
                    .foregroundStyle(.secondary)
            }
        }
        .navigationSplitViewStyle(.balanced)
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
