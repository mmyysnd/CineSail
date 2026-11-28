import unittest

from soak import memory_trend


def observations(values):
    return [(hour * 3600 + sample * 30, value + sample % 3)
            for hour, value in enumerate(values) for sample in range(120)]


class MemoryTrendTests(unittest.TestCase):
    def test_initial_warmup_then_plateau(self):
        trend = memory_trend(observations([80, 75] + [42] * 22))
        self.assertTrue(trend['withinGuardrails'])
        self.assertEqual((trend['lateMinusEarlyMiB'], trend['slopeMiBPerHour']), (0, 0))

    def test_continuous_increase(self):
        trend = memory_trend(observations([40 + hour for hour in range(24)]))
        self.assertFalse(trend['withinGuardrails'])
        self.assertEqual(trend['slopeMiBPerHour'], 1)

    def test_late_step_not_hidden_by_flat_slope(self):
        trend = memory_trend(observations([40] * 20 + [52] * 4))
        self.assertFalse(trend['withinGuardrails'])
        self.assertEqual(trend['lateMinusEarlyMiB'], 12)

    def test_missing_hour_fails_closed(self):
        with self.assertRaisesRegex(RuntimeError, '采样不足'):
            memory_trend(observations([40] * 23))
