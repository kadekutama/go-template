package payments

import (
	"go.uber.org/fx"

	appport "github.com/kadekutama/go-template/internal/application/port"
)

// Module registers the payment processor adapter in an fx container. E11/E14
// composition roots supply Params; this task validates the graph with
// fx.ValidateApp/fxtest but does not register it in the shared root.
func Module() fx.Option {
	return fx.Module("payments",
		fx.Provide(NewProcessor),
		fx.Provide(func(processor *Processor) appport.PaymentProcessor {
			return processor
		}),
	)
}
