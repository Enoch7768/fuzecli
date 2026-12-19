import unittest

try:
    import torch
except ImportError:
    torch = None

if torch is not None:
    from model import FuzeAIConfig, FuzeAIModel


@unittest.skipIf(torch is None, 'PyTorch is installed in the CPU training runtime, not the lightweight Go CI image')
class FuzeAIModelTests(unittest.TestCase):
    def setUp(self) -> None:
        torch.manual_seed(7)
        self.config = FuzeAIConfig(
            vocab_size=97,
            hidden_size=64,
            num_layers=2,
            num_heads=4,
            intermediate_size=128,
            max_seq_len=32,
        )
        self.model = FuzeAIModel(self.config).cpu().eval()

    def test_forward_shape_and_causal_loss(self) -> None:
        tokens = torch.randint(0, self.config.vocab_size, (2, 12))
        output = self.model(tokens, labels=tokens)
        self.assertEqual(tuple(output["logits"].shape), (2, 12, self.config.vocab_size))
        self.assertEqual(output["loss"].ndim, 0)
        self.assertTrue(torch.isfinite(output["loss"]).item())

    def test_future_tokens_do_not_change_earlier_logits(self) -> None:
        first = torch.tensor([[1, 2, 3, 4, 5, 6]])
        changed_future = torch.tensor([[1, 2, 3, 90, 91, 92]])
        with torch.inference_mode():
            a = self.model(first)["logits"]
            b = self.model(changed_future)["logits"]
        torch.testing.assert_close(a[:, :3], b[:, :3], rtol=1e-5, atol=1e-6)

    def test_embeddings_are_tied_when_configured(self) -> None:
        self.assertIs(self.model.token_embeddings.weight, self.model.lm_head.weight)

    def test_parameter_count_deduplicates_tied_weights(self) -> None:
        self.assertEqual(self.model.parameter_count(), sum(p.numel() for p in self.model.parameters()))
        self.assertEqual(self.config.expected_parameter_count(), self.model.parameter_count())

    def test_rejects_oversized_sequence(self) -> None:
        with self.assertRaisesRegex(ValueError, "maximum"):
            self.model(torch.ones((1, 33), dtype=torch.long))

    def test_pilot_and_600m_presets(self) -> None:
        pilot = FuzeAIConfig.preset("pilot")
        target = FuzeAIConfig.preset("600m")
        self.assertEqual(pilot.num_layers, 8)
        target_parameters = target.expected_parameter_count()
        self.assertGreater(target_parameters, 600_000_000)
        self.assertLess(target_parameters, 650_000_000)


if __name__ == "__main__":
    unittest.main()
