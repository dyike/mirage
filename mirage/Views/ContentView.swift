import SwiftUI

struct ContentView: View {
    @EnvironmentObject private var coordinator: AppCoordinator

    var body: some View {
        TabView {
            NavigationStack {
                NearbyDevicesView()
            }
            .tabItem {
                Label("附近", systemImage: "antenna.radiowaves.left.and.right")
            }

            NavigationStack {
                LinksView()
            }
            .tabItem {
                Label("链接", systemImage: "display.2")
            }

            NavigationStack {
                SettingsView()
            }
            .tabItem {
                Label("设置", systemImage: "gear")
            }
        }
        .fullScreenCover(item: $coordinator.activeSession) { session in
            SessionContainer(session: session)
        }
    }
}

private struct SessionContainer: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @StateObject var session: VNCSessionViewModel

    init(session: VNCSessionViewModel) {
        _session = StateObject(wrappedValue: session)
    }

    var body: some View {
        NavigationStack {
            VNCSessionView(viewModel: session)
                .toolbar {
                    ToolbarItem(placement: .navigationBarLeading) {
                        Button("关闭") {
                            coordinator.closeSession()
                        }
                    }
                }
        }
        .interactiveDismissDisabled()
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
