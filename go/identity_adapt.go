package rbacbootstrap

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// GraphQLCarrier 是 store-graphql 常见的 {request, serverContext} 输入的最小表示。
// ServerContext 仅为接入方保留，本库不读取。
type GraphQLCarrier struct {
	Request       *http.Request
	ServerContext any
}

// CarrierProvider 是通用皮载体适配函数。它不声称与任何现有 Go 皮肤的
// ContextProvider 签名直接一致；接入方可在自己的钩子中转换 carrier 与 ctx。
type CarrierProvider func(ctx context.Context, carrier any) (*Identity, error)

// Adapt 将解码器包装为三种 Node 同名皮肤的通用 bag 提取器。
// 支持的 carrier 见 carrierBag；未知皮名或 nil decoder 在构造期报错。
func Adapt(skin string, decode Decoder) (CarrierProvider, error) {
	if decode == nil {
		return nil, errors.New("identity.adapt 需要解码器函数")
	}
	switch skin {
	case "store-api", "store-grpc", "store-graphql":
		return func(ctx context.Context, carrier any) (*Identity, error) {
			bag, err := carrierBag(skin, carrier)
			if err != nil {
				return nil, err
			}
			return decode(ctx, bag)
		}, nil
	default:
		return nil, fmt.Errorf("identity.adapt 未知皮名: %s", skin)
	}
}

func carrierBag(skin string, carrier any) (Bag, error) {
	switch skin {
	case "store-api":
		return httpCarrierBag(carrier)
	case "store-graphql":
		switch value := carrier.(type) {
		case GraphQLCarrier:
			return requestBag(value.Request), nil
		case *GraphQLCarrier:
			if value == nil {
				return Bag{}, nil
			}
			return requestBag(value.Request), nil
		case map[string]any:
			if nested, ok := value["request"]; ok {
				return httpCarrierBag(nested)
			}
			return httpCarrierBag(value)
		default:
			return httpCarrierBag(carrier)
		}
	case "store-grpc":
		switch value := carrier.(type) {
		case []MetadataEntry:
			return MetadataBag(value), nil
		case map[string]any:
			return BagFromValues(value), nil
		case map[string]string:
			return BagFromStringMap(value), nil
		case map[string][]string:
			return BagFromStringSlices(value), nil
		case Bag:
			return value, nil
		default:
			return nil, fmt.Errorf("store-grpc carrier 须为 []MetadataEntry、map[string]any 或 Bag，实际 %T", carrier)
		}
	default:
		return nil, fmt.Errorf("identity.adapt 未知皮名: %s", skin)
	}
}

func httpCarrierBag(carrier any) (Bag, error) {
	switch value := carrier.(type) {
	case *http.Request:
		return requestBag(value), nil
	case http.Request:
		return requestBag(&value), nil
	case http.Header:
		return HeadersBag(value), nil
	case map[string]any:
		if headers, ok := value["headers"]; ok {
			return httpCarrierBag(headers)
		}
		return BagFromValues(value), nil
	case map[string]string:
		return BagFromStringMap(value), nil
	case map[string][]string:
		return BagFromStringSlices(value), nil
	case Bag:
		return value, nil
	case nil:
		return Bag{}, nil
	default:
		return nil, fmt.Errorf("HTTP carrier 须为 *http.Request、http.Header、map 或 Bag，实际 %T", carrier)
	}
}

func requestBag(request *http.Request) Bag {
	if request == nil {
		return Bag{}
	}
	return HeadersBag(request.Header)
}
