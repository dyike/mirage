import SwiftUI

struct ConnectionListView: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @State private var newProfile = VNCConnectionProfile(name: "", host: "", port: 5900, requiresPassword: false)
    @State private var showingAddSheet = false

    var body: some View {
        List {
            Section("保存的连接") {
                ForEach(coordinator.connections) { profile in
                    Button {
                        coordinator.createSession(from: profile)
                    } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 4) {
                                Text(profile.name)
                                    .font(.headline)
                                Text("\(profile.host):\(profile.port)")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            if coordinator.activeSession?.profile.id == profile.id {
                                Image(systemName: "checkmark.circle.fill")
                                    .foregroundStyle(.blue)
                            }
                        }
                        .padding(.vertical, 4)
                    }
                    .buttonStyle(.plain)
                    .contentShape(Rectangle())
                    .listRowBackground(activeBackground(for: profile))
                }
                .onDelete(perform: deleteProfiles)
            }
        }
        .listStyle(.sidebar)
        .navigationTitle("连接")
        .toolbar {
            ToolbarItem(placement: .navigationBarTrailing) {
                Button("新增") {
                    newProfile = VNCConnectionProfile(name: "", host: "", port: 5900, requiresPassword: false)
                    showingAddSheet = true
                }
            }
            ToolbarItem(placement: .navigationBarTrailing) {
                EditButton()
            }
        }
        .sheet(isPresented: $showingAddSheet) {
            NavigationStack {
                ConnectionFormView(profile: $newProfile) { profile in
                    coordinator.connections.append(profile)
                    coordinator.createSession(from: profile)
                }
            }
        }
    }

    private func deleteProfiles(at offsets: IndexSet) {
        coordinator.connections.remove(atOffsets: offsets)
    }

    private func activeBackground(for profile: VNCConnectionProfile) -> Color {
        coordinator.activeSession?.profile.id == profile.id ? Color.accentColor.opacity(0.12) : Color.clear
    }
}

#if DEBUG
struct ConnectionListView_Previews: PreviewProvider {
    static var previews: some View {
        ConnectionListView()
            .environmentObject(AppCoordinator())
    }
}
#endif
