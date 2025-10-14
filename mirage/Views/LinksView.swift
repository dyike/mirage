import SwiftUI

struct LinksView: View {
    var body: some View {
        ConnectionListView()
    }
}

#if DEBUG
struct LinksView_Previews: PreviewProvider {
    static var previews: some View {
        NavigationStack {
            LinksView()
                .environmentObject(AppCoordinator())
        }
    }
}
#endif
