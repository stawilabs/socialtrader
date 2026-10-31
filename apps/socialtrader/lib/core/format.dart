/// Display helpers for on-chain integers. The app never does money math in doubles.
String formatBps(int bps) {
  final sign = bps > 0 ? '+' : (bps < 0 ? '-' : '');
  final abs = bps.abs();
  final whole = abs ~/ 100;
  final frac = (abs % 100).toString().padLeft(2, '0');
  return '$sign$whole.$frac%';
}

/// Render a raw token amount with `decimals` as a fixed-point string with up to `maxFrac` fraction digits.
String formatUnits(String raw, int decimals, {int maxFrac = 2}) {
  final v = BigInt.tryParse(raw);
  if (v == null) return raw;
  final neg = v.isNegative;
  final a = v.abs().toString().padLeft(decimals + 1, '0');
  final whole = a.substring(0, a.length - decimals);
  var frac = a.substring(a.length - decimals);
  if (frac.length > maxFrac) frac = frac.substring(0, maxFrac);
  frac = frac.replaceAll(RegExp(r'0+$'), '');
  return '${neg ? '-' : ''}$whole${frac.isEmpty ? '' : '.$frac'}';
}

/// NAV per share is scaled by 1e18; show it as a plain multiplier like 1.05.
String formatNavPerShare(String raw) => formatUnits(raw, 18, maxFrac: 4);

final _digits = RegExp(r'^[0-9]+$');

/// Decimal digits only (no sign, hex or fraction) and greater than zero.
bool isPositiveWholeNumber(String s) {
  final t = s.trim();
  if (!_digits.hasMatch(t)) return false;
  return BigInt.parse(t) > BigInt.zero;
}
