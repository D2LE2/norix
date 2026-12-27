import { create } from '@bufbuild/protobuf'
import { wasmClient } from '../../../api/clients'
import {
  CreateWasmFunctionRequestSchema,
  DeleteWasmFunctionRequestSchema,
  ListWasmFunctionsRequestSchema,
  type WasmFunction,
} from '../../../gen/v1/wasm_pb'

export async function listWasmFunctions(): Promise<WasmFunction[]> {
  return (await wasmClient.listWasmFunctions(create(ListWasmFunctionsRequestSchema, {}))).functions
}

/** Without limits: the panel sets its own. */
export async function createWasmFunction(input: { projectId: string; name: string; imageRef: string }): Promise<void> {
  await wasmClient.createWasmFunction(create(CreateWasmFunctionRequestSchema, input))
}

export async function deleteWasmFunction(id: string): Promise<void> {
  await wasmClient.deleteWasmFunction(create(DeleteWasmFunctionRequestSchema, { id }))
}
