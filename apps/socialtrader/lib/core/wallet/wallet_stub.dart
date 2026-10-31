/// Non-web platforms: connect is manual address entry; send requires browser or WC (next).
Future<String> platformConnect() async {
  throw UnsupportedError(
    'On ${Uri.base.scheme.isEmpty ? "this platform" : "mobile/desktop"}, '
    'paste a wallet address for portfolio views, or use Flutter web with MetaMask for signing. '
    'WalletConnect multi-platform signing is next.',
  );
}

Future<String> platformSendTransaction({
  required String from,
  required String to,
  required String data,
  required String value,
  required int chainId,
}) async {
  throw UnsupportedError(
    'Transaction signing on mobile/desktop needs WalletConnect. '
    'Run on Chrome with MetaMask for full trade flow, or use cast/CLI. '
    'Prepared calldata is still built by the API.',
  );
}
