import SwiftUI

struct ConnectionFormView: View {
    @Environment(\.dismiss) private var dismiss
    @Binding var profile: VNCConnectionProfile
    var onSave: (VNCConnectionProfile) -> Void
    var title: String = "新建连接"

    @State private var username: String = ""
    @State private var password: String = ""

    private static let portFormatter: NumberFormatter = {
        let formatter = NumberFormatter()
        formatter.numberStyle = .none
        formatter.allowsFloats = false
        formatter.minimum = 1
        formatter.maximum = 65535
        return formatter
    }()

    var body: some View {
        Form {
            Section("基本信息") {
                TextField("名称", text: $profile.name)
                TextField("服务器地址", text: $profile.host)
                    .textInputAutocapitalization(.never)
                    .keyboardType(.URL)
                TextField("端口", value: $profile.port, formatter: Self.portFormatter)
                    .keyboardType(.numberPad)
            }

            Section("认证") {
                Toggle("需要密码", isOn: $profile.requiresPassword)
                if profile.requiresPassword {
                    TextField("用户名（macOS 屏幕共享等需要）", text: $username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .onChange(of: username) { newValue in
                            let trimmed = newValue.trimmingCharacters(in: .whitespacesAndNewlines)
                            profile.username = trimmed.isEmpty ? nil : trimmed
                        }
                    SecureField("密码", text: $password)
                        .onChange(of: password) { newValue in
                            profile.password = newValue
                        }
                }
            }
        }
        .navigationTitle(title)
        .toolbar {
            ToolbarItem(placement: .cancellationAction) {
                Button("取消") { dismiss() }
            }
            ToolbarItem(placement: .confirmationAction) {
                Button("保存") {
                    var copy = profile
                    let trimmedUsername = username.trimmingCharacters(in: .whitespacesAndNewlines)
                    copy.username = profile.requiresPassword && !trimmedUsername.isEmpty ? trimmedUsername : nil
                    copy.password = profile.requiresPassword ? password : nil
                    onSave(copy)
                    dismiss()
                }
                .disabled(!isValid)
            }
        }
        .onAppear {
            username = profile.username ?? ""
            password = profile.password ?? ""
        }
    }

    private var isValid: Bool {
        !profile.name.isEmpty && !profile.host.isEmpty && profile.port > 0
    }
}

#if DEBUG
struct ConnectionFormView_Previews: PreviewProvider {
    static var previews: some View {
        NavigationStack {
            ConnectionFormView(
                profile: .constant(
                    .init(name: "我的服务器", host: "192.168.5.82", port: 5900, requiresPassword: true, username: "alice", password: "secret")
                )
            ) { _ in }
        }
    }
}
#endif
