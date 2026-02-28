package proto

import (
	"context"
	"encoding/json"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/encoding"
)

// We use a JSON-based codec for simplicity. In production, protobuf would be used.
// This allows the hand-written types to work over gRPC without code generation.

const codecName = "json"

func init() {
	encoding.RegisterCodec(JSONCodec{})
}

// JSONCodec is a gRPC codec that uses JSON encoding.
type JSONCodec struct{}

func (JSONCodec) Marshal(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

func (JSONCodec) Unmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}

func (JSONCodec) Name() string {
	return codecName
}

// ─── Agent service descriptor ───────────────────────────────────────────────

var agentServiceDesc = grpc.ServiceDesc{
	ServiceName: "indus.IndusAgent",
	HandlerType: (*IndusAgentServer)(nil),
	Methods: []grpc.MethodDesc{
		{
			MethodName: "Heartbeat",
			Handler:    heartbeatHandler,
		},
	},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "RunScenario",
			Handler:       runScenarioHandler,
			ServerStreams: true,
			ClientStreams: true,
		},
	},
	Metadata: "indus.proto",
}

func heartbeatHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	req := &HeartbeatRequest{}
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(IndusAgentServer).Heartbeat(ctx, req)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: "/indus.IndusAgent/Heartbeat",
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(IndusAgentServer).Heartbeat(ctx, req.(*HeartbeatRequest))
	}
	return interceptor(ctx, req, info, handler)
}

type agentRunScenarioStream struct {
	grpc.ServerStream
}

func (s *agentRunScenarioStream) Send(m *MetricsBatch) error {
	return s.ServerStream.SendMsg(m)
}

func (s *agentRunScenarioStream) Recv() (*AgentCommand, error) {
	m := &AgentCommand{}
	if err := s.ServerStream.RecvMsg(m); err != nil {
		return nil, err
	}
	return m, nil
}

func runScenarioHandler(srv interface{}, stream grpc.ServerStream) error {
	return srv.(IndusAgentServer).RunScenario(&agentRunScenarioStream{stream})
}

// RegisterAgentServer registers the agent gRPC server.
func RegisterAgentServer(s *grpc.Server, srv IndusAgentServer) {
	s.RegisterService(&agentServiceDesc, srv)
}

// ─── Controller service descriptor ─────────────────────────────────────────

var controllerServiceDesc = grpc.ServiceDesc{
	ServiceName: "indus.IndusController",
	HandlerType: (*IndusControllerServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "StartRun", Handler: startRunHandler},
		{MethodName: "GetRunStatus", Handler: getRunStatusHandler},
		{MethodName: "ListAgents", Handler: listAgentsHandler},
		{MethodName: "GetReport", Handler: getReportHandler},
	},
	Streams: []grpc.StreamDesc{
		{
			StreamName:    "StreamProgress",
			Handler:       streamProgressHandler,
			ServerStreams: true,
		},
	},
	Metadata: "indus.proto",
}

func startRunHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	req := &StartRunRequest{}
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(IndusControllerServer).StartRun(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/indus.IndusController/StartRun"}
	handler := func(ctx context.Context, r interface{}) (interface{}, error) {
		return srv.(IndusControllerServer).StartRun(ctx, r.(*StartRunRequest))
	}
	return interceptor(ctx, req, info, handler)
}

func getRunStatusHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	req := &RunStatusRequest{}
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(IndusControllerServer).GetRunStatus(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/indus.IndusController/GetRunStatus"}
	handler := func(ctx context.Context, r interface{}) (interface{}, error) {
		return srv.(IndusControllerServer).GetRunStatus(ctx, r.(*RunStatusRequest))
	}
	return interceptor(ctx, req, info, handler)
}

func listAgentsHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	req := &ListAgentsRequest{}
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(IndusControllerServer).ListAgents(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/indus.IndusController/ListAgents"}
	handler := func(ctx context.Context, r interface{}) (interface{}, error) {
		return srv.(IndusControllerServer).ListAgents(ctx, r.(*ListAgentsRequest))
	}
	return interceptor(ctx, req, info, handler)
}

func getReportHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	req := &ReportRequest{}
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(IndusControllerServer).GetReport(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/indus.IndusController/GetReport"}
	handler := func(ctx context.Context, r interface{}) (interface{}, error) {
		return srv.(IndusControllerServer).GetReport(ctx, r.(*ReportRequest))
	}
	return interceptor(ctx, req, info, handler)
}

type controllerStreamProgressStream struct {
	grpc.ServerStream
}

func (s *controllerStreamProgressStream) Send(m *RunProgress) error {
	return s.ServerStream.SendMsg(m)
}

func streamProgressHandler(srv interface{}, stream grpc.ServerStream) error {
	req := &StreamProgressRequest{}
	if err := stream.RecvMsg(req); err != nil {
		return err
	}
	return srv.(IndusControllerServer).StreamProgress(req, &controllerStreamProgressStream{stream})
}

// RegisterControllerServer registers the controller gRPC server.
func RegisterControllerServer(s *grpc.Server, srv IndusControllerServer) {
	s.RegisterService(&controllerServiceDesc, srv)
}

// ─── Client stubs ───────────────────────────────────────────────────────────

// AgentClient is a client for the IndusAgent service.
type AgentClient struct {
	cc grpc.ClientConnInterface
}

func NewAgentClient(cc grpc.ClientConnInterface) *AgentClient {
	return &AgentClient{cc: cc}
}

func (c *AgentClient) RunScenario(ctx context.Context, opts ...grpc.CallOption) (IndusAgent_RunScenarioClient, error) {
	desc := &grpc.StreamDesc{
		StreamName:    "RunScenario",
		ServerStreams: true,
		ClientStreams: true,
	}
	stream, err := c.cc.NewStream(ctx, desc, "/indus.IndusAgent/RunScenario", opts...)
	if err != nil {
		return nil, err
	}
	return &agentRunScenarioClientStream{stream}, nil
}

func (c *AgentClient) Heartbeat(ctx context.Context, req *HeartbeatRequest, opts ...grpc.CallOption) (*HeartbeatResponse, error) {
	resp := &HeartbeatResponse{}
	err := c.cc.Invoke(ctx, "/indus.IndusAgent/Heartbeat", req, resp, opts...)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

type agentRunScenarioClientStream struct {
	grpc.ClientStream
}

func (s *agentRunScenarioClientStream) Send(m *AgentCommand) error {
	return s.ClientStream.SendMsg(m)
}

func (s *agentRunScenarioClientStream) Recv() (*MetricsBatch, error) {
	m := &MetricsBatch{}
	if err := s.ClientStream.RecvMsg(m); err != nil {
		return nil, err
	}
	return m, nil
}

// ControllerClient is a client for the IndusController service.
type ControllerClient struct {
	cc grpc.ClientConnInterface
}

func NewControllerClient(cc grpc.ClientConnInterface) *ControllerClient {
	return &ControllerClient{cc: cc}
}

func (c *ControllerClient) StartRun(ctx context.Context, req *StartRunRequest, opts ...grpc.CallOption) (*StartRunResponse, error) {
	resp := &StartRunResponse{}
	err := c.cc.Invoke(ctx, "/indus.IndusController/StartRun", req, resp, opts...)
	return resp, err
}

func (c *ControllerClient) GetRunStatus(ctx context.Context, req *RunStatusRequest, opts ...grpc.CallOption) (*RunStatusResponse, error) {
	resp := &RunStatusResponse{}
	err := c.cc.Invoke(ctx, "/indus.IndusController/GetRunStatus", req, resp, opts...)
	return resp, err
}

func (c *ControllerClient) ListAgents(ctx context.Context, req *ListAgentsRequest, opts ...grpc.CallOption) (*ListAgentsResponse, error) {
	resp := &ListAgentsResponse{}
	err := c.cc.Invoke(ctx, "/indus.IndusController/ListAgents", req, resp, opts...)
	return resp, err
}

func (c *ControllerClient) GetReport(ctx context.Context, req *ReportRequest, opts ...grpc.CallOption) (*ReportResponse, error) {
	resp := &ReportResponse{}
	err := c.cc.Invoke(ctx, "/indus.IndusController/GetReport", req, resp, opts...)
	return resp, err
}

func (c *ControllerClient) StreamProgress(ctx context.Context, req *StreamProgressRequest, opts ...grpc.CallOption) (IndusController_StreamProgressClient, error) {
	desc := &grpc.StreamDesc{
		StreamName:    "StreamProgress",
		ServerStreams: true,
	}
	stream, err := c.cc.NewStream(ctx, desc, "/indus.IndusController/StreamProgress", opts...)
	if err != nil {
		return nil, err
	}
	if err := stream.SendMsg(req); err != nil {
		return nil, fmt.Errorf("sending StreamProgress request: %w", err)
	}
	if err := stream.CloseSend(); err != nil {
		return nil, fmt.Errorf("closing send: %w", err)
	}
	return &controllerStreamProgressClientStream{stream}, nil
}

type controllerStreamProgressClientStream struct {
	grpc.ClientStream
}

func (s *controllerStreamProgressClientStream) Recv() (*RunProgress, error) {
	m := &RunProgress{}
	if err := s.ClientStream.RecvMsg(m); err != nil {
		return nil, err
	}
	return m, nil
}
