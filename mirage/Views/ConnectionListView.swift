import SwiftUI

struct ConnectionListView: View {
    @EnvironmentObject private var coordinator: AppCoordinator
    @State private var newProfile = VNCConnectionProfile(name: "", host: "", port: 5900, requiresPassword: false)
    @State private var showingAddSheet = false
    @State private var editingProfile: VNCConnectionProfile?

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
                    .swipeActions(edge: .trailing, allowsFullSwipe: false) {
                        Button("编辑") {
                            editingProfile = profile
                        }
                        .tint(.orange)
                    }
                }
                .onDelete(perform: deleteProfiles)
            }
        }
        .listStyle(.sidebar)
        .navigationTitle("连接")
        .toolbar {
            ToolbarItem(placement: .navigationBarTrailing) {
                Button("新增") {
                    newProfile = VNCConnectionProfile(
                        name: "",
                        host: "",
                        port: UInt16(clamping: coordinator.settings.defaultPort),
                        requiresPassword: false
                    )
                    showingAddSheet = true
                }
            }
            ToolbarItem(placement: .navigationBarTrailing) {
                EditButton()
            }
        }
        .sheet(isPresented: $showingAddSheet) {
            NavigationStack {
                ConnectionFormView(profile: $newProfile, title: "新建连接") { profile in
                    coordinator.connections.append(profile)
                    coordinator.createSession(from: profile)
                }
            }
        }
        .sheet(item: $editingProfile) { profile in
            NavigationStack {
                ConnectionFormView(
                    profile: binding(for: profile),
                    onSave: { updatedProfile in
                        saveEditedProfile(updatedProfile)
                    },
                    title: "编辑连接"
                )
            }
        }
    }

    private func deleteProfiles(at offsets: IndexSet) {
        coordinator.connections.remove(atOffsets: offsets)
    }

    private func binding(for profile: VNCConnectionProfile) -> Binding<VNCConnectionProfile> {
        Binding(
            get: { editingProfile ?? profile },
            set: { editingProfile = $0 }
        )
    }

    private func saveEditedProfile(_ profile: VNCConnectionProfile) {
        guard let index = coordinator.connections.firstIndex(where: { $0.id == profile.id }) else { return }
        coordinator.connections[index] = profile
        editingProfile = nil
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
