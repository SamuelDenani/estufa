# Requests on the phone (Samsung S25)

The core pushes each new request to the ntfy server. The ntfy app
shows it with two buttons: **Feito** (done) and **Ignorar** (dismiss). Each
button calls the core over Tailscale with a one-time token, so a button works
once and only for its own request. A tap on the notification opens the request in
the panel, when `PANEL_URL` is set.

## Once

1. Install Tailscale on the phone and sign in to the same tailnet as the server.
   Check that the phone opens `http://<server>.<tailnet>.ts.net:8090` in the
   browser.
2. Install **ntfy** from the Play Store (or F-Droid).
3. In ntfy: **Settings → Manage users → Add user**
   - Service URL: the `NTFY_BASE_URL` of the deploy, for example
     `http://server.tailnet-name.ts.net:8090`
   - Username: `phone`
   - Password: the plain password whose hash is `NTFY_PHONE_PASSWORD_HASH`
4. Back on the main screen: **+ → Subscribe to topic**
   - Topic: `greenhouse`
   - Tick **Use another server** and pick the server address.
5. Optional, so it arrives with the screen off: in ntfy settings keep
   **Instant delivery** on for this subscription, and in Android settings set
   battery for ntfy to **Unrestricted**.

## What arrives

- Title: the kind of request (Solo seco, Ar quente, Nó sem dados...).
- Text: what is wrong, the value and the plant profile limit, in Portuguese.
- **Feito**: you handled it. The request closes as `done`. If the value is
  still out of range later, the system asks again after the rule delay.
- **Ignorar**: the request closes as `dismissed` and the system stays quiet
  about it until the value goes back in range.
- Requests also close by themselves when the value goes back in range.

The phone user can only read the topic; only the core can publish to it.

## The panel on the phone

Open the panel address in the browser and use **Install app** in its menu. In
Brave that may only make a shortcut; Chrome installs it. It opens with no
network, with the last readings and the time they are from. Feito and Ignorar
need the connection.
