import unittest

try:
    import torch
except ImportError:
    torch = None

if torch is not None:
    from generate_cpu import sample_next_token


@unittest.skipIf(torch is None, "PyTorch is installed in the CPU training runtime")
class FuzeAIGenerationTests(unittest.TestCase):
    def test_greedy_generation_selects_highest_logit(self) -> None:
        logits = torch.tensor([0.0, 3.0, 1.0])
        token = sample_next_token(logits, 0.0, 1.0, torch.Generator().manual_seed(1))
        self.assertEqual(int(token.item()), 1)

    def test_top_p_sampling_is_reproducible(self) -> None:
        logits = torch.tensor([4.0, 3.0, 2.0, 1.0])
        first = sample_next_token(logits, 0.8, 0.8, torch.Generator().manual_seed(9))
        second = sample_next_token(logits, 0.8, 0.8, torch.Generator().manual_seed(9))
        self.assertTrue(torch.equal(first, second))


if __name__ == "__main__":
    unittest.main()
