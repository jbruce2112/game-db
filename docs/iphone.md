# iPhone app

You need a Mac with Xcode, and iOS 17 or later.

## Install it

1. Open `ios/GameDB.xcodeproj` in Xcode.
2. To use your own phone, open the GameDB target's Signing & Capabilities tab, choose your team, and change the bundle identifier to one of your own. The Simulator needs neither.
3. Pick your iPhone or a Simulator at the top of the window, and press Run.

On Xcode 26, if no Simulator is listed, install the matching iOS platform under Settings > Components. The Simulator has no camera, so type barcodes instead of scanning them.

Apps signed with a free Apple account stop opening after 7 days and have to be installed again. A paid Apple Developer account avoids that.

## Connect it to your server

The app works without a server, but lookups and sync need one. In Settings, enter the server's full address with its port, such as `http://192.168.1.50:8080`, and your `APP_PASSWORD`.

If it can't connect, see [When a device can't connect](server.md#when-a-device-cant-connect).

Update the server before the app. With an older server, the app hides Music and Movies, and syncing can clear the editions saved on the phone.
