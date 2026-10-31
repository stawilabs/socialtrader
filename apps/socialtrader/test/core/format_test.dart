import 'package:flutter_test/flutter_test.dart';
import 'package:socialtrader/core/format.dart';

void main() {
  test('format_isPositiveWholeNumberRejectsHexSignAndZero', () {
    expect(isPositiveWholeNumber('250000000'), isTrue);
    expect(isPositiveWholeNumber(' 1 '), isTrue);
    expect(isPositiveWholeNumber('0'), isFalse);
    expect(isPositiveWholeNumber('0x10'), isFalse);
    expect(isPositiveWholeNumber('+5'), isFalse);
    expect(isPositiveWholeNumber('-5'), isFalse);
    expect(isPositiveWholeNumber('1.5'), isFalse);
    expect(isPositiveWholeNumber(''), isFalse);
  });

  test('format_unitsAndBps', () {
    expect(formatUnits('525000000', 6), '525');
    expect(formatUnits('525500000', 6), '525.5');
    expect(formatUnits('1', 6), '0');
    expect(formatUnits('1', 6, maxFrac: 6), '0.000001');
    expect(formatBps(1000), '+10.00%');
    expect(formatBps(-5), '-0.05%');
    expect(formatBps(0), '0.00%');
  });
}
