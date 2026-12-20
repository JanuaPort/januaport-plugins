package mediator

import (
	"context"
	"encoding/json"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// Die alten Grenz- und Logtests sprechen private Namen an. Dieser Testadapter
// reicht ihre Rahmen synchron an dieselbe Schleife wie der Unix-Kanal.
const maxToolResultBytes = laufkern.MaxToolResultBytes

var toolResultFits = laufkern.ToolResultFits

type inFrame struct{ payload []byte }
type attachment struct{ frames chan inFrame }
type runner struct {
	frames chan frame.Input
	sc     *sbConn
	a      *attachment
	result chan laufkern.Ergebnis
	cancel context.CancelFunc
}

func (r *runner) handle(ctx context.Context, f inFrame, wall *time.Timer) {
	if r.result == nil {
		ctx, r.cancel = context.WithCancel(ctx)
		if r.sc == nil {
			r.sc = &sbConn{}
		}

		r.frames = make(chan frame.Input)
		r.result = make(chan laufkern.Ergebnis, 1)
		k := unixKanal{r.sc, &socketAttachment{frames: r.frames}}
		go func() { r.result <- laufkern.Run(ctx, k, laufkern.Spec{Wall: wall.C}, nil, nil) }()
	}
	r.frames <- frame.Input{Payload: f.payload}
}

func (r *runner) loop(ctx context.Context, _ *time.Timer) (laufkern.Ergebnis, []byte) {
	defer r.cancel()
	if ctx.Err() != nil {
		r.cancel()
	}
	got := <-r.result
	return got, got.Output
}

func (r *runner) end(end, _ string) (laufkern.Ergebnis, []byte) {
	ex := frame.Exited{Type: frame.TypeExited}
	if end != contract.EndOK {
		ex.Code = 1
	}
	p, _ := json.Marshal(ex)
	r.frames <- frame.Input{Payload: p}
	return r.loop(context.Background(), nil)
}
