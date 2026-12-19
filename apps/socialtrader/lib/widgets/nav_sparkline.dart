import 'package:material_ui/material_ui.dart';
import 'package:socialtrader/core/api/api_client.dart';

/// Minimal line chart of NAV per share. Draws nothing meaningful with fewer than two points.
class NavSparkline extends StatelessWidget {
  const NavSparkline({super.key, required this.series, required this.color, this.height = 72});

  final List<NavPoint> series;
  final Color color;
  final double height;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      height: height,
      width: double.infinity,
      child: CustomPaint(
        painter: _Painter(series.map((p) => BigInt.tryParse(p.navPerShare) ?? BigInt.zero).toList(), color),
      ),
    );
  }
}

class _Painter extends CustomPainter {
  _Painter(this.values, this.color);
  final List<BigInt> values;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    if (values.length < 2) return;
    final lo = values.reduce((a, b) => a < b ? a : b);
    final hi = values.reduce((a, b) => a > b ? a : b);
    final span = (hi - lo) == BigInt.zero ? BigInt.one : hi - lo;
    final path = Path();
    for (var i = 0; i < values.length; i++) {
      final x = size.width * i / (values.length - 1);
      final norm = ((values[i] - lo) * BigInt.from(10000) ~/ span).toDouble() / 10000;
      final y = size.height - norm * (size.height - 8) - 4;
      if (i == 0) {
        path.moveTo(x, y);
      } else {
        path.lineTo(x, y);
      }
    }
    canvas.drawPath(
      path,
      Paint()
        ..color = color
        ..strokeWidth = 2
        ..style = PaintingStyle.stroke
        ..strokeJoin = StrokeJoin.round,
    );
  }

  @override
  bool shouldRepaint(covariant _Painter old) => old.values != values || old.color != color;
}
