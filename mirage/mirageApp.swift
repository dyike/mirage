//
//  mirageApp.swift
//  mirage
//
//  Created by ityike on 10/11/25.
//

import SwiftUI

@main
struct mirageApp: App {
    @StateObject private var coordinator = AppCoordinator()

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environmentObject(coordinator)
        }
    }
}
